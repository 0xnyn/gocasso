package shaping

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// HandleVariants is handle_variants, step 11: it gives nodes, and links to
// them, the type of their variant, such as aws_alb for an aws_lb.
//
// Upstream quirk (KW-98): nodes and links are renamed independently, each from
// different metadata, so a link may keep a name that is no longer a node's, or
// get one that never was. Metadata is copied to a link's new name but not to a
// node's.
//
// Python raises an IndexError on a node without a dot in its name; this returns
// an error.
func HandleVariants(_ context.Context, st *enrich.State, env enrich.Env) error {
	v := variants{st: st, env: env, special: map[string]bool{}}
	for _, p := range env.Rules.SpecialResources() {
		v.special[p.Key] = true
	}
	if st.Corrects(enrich.KW98) {
		v.renameTogether()
		return nil
	}
	for _, node := range st.Graph.Keys() {
		// Upstream quirk (KW-19): every dot separates, so a for_each key is cut at its
		// first dot: aws_lb.a["b.c"] becomes aws_alb.a["b.
		parts := strings.Split(graph.NoModuleName(node), ".")
		if len(parts) < 2 {
			return fmt.Errorf("node %q is not of the form type.name", node)
		}
		renamed := node
		if kind := v.ofNode(node); kind != "" && !v.special[parts[0]] {
			// Upstream quirk (KW-28): the module path is lost, so resources of two
			// modules can become one node, with the links of the last (KW-28).
			renamed = v.newName(node, kind, kind+"."+parts[1])
			st.RenameNode(node, renamed, false, false)
			if graph.ModuleAddress(node) != "" && st.Corrects(enrich.KW28) {
				v.copyMeta(node, renamed)
			}
		}
		v.renameLinks(node, renamed)
	}
	return nil
}

type variants struct {
	st      *enrich.State
	env     enrich.Env
	special map[string]bool // types that a handler takes care of
}

// newName returns the name of a node or link as a variant. With the correction
// of KW-28 it keeps its module, with that of KW-19 its whole key. faithful is the
// reference's.
func (v *variants) newName(node, kind, faithful string) string {
	module, name := graph.ModuleAddress(node), faithful
	if v.st.Corrects(enrich.KW19) || module != "" && v.st.Corrects(enrich.KW28) {
		parts := graph.AddressParts(node)
		name = parts[len(parts)-1]
		if !v.st.Corrects(enrich.KW19) {
			name, _, _ = strings.Cut(name, ".")
		}
		name = kind + "." + name
	}
	if name != faithful && module == "" {
		v.st.MarkCorrected(enrich.KW19)
	}
	if module != "" && v.st.Corrects(enrich.KW28) {
		v.st.MarkCorrected(enrich.KW28)
		return module + "." + name
	}
	return name
}

// copyMeta gives a renamed node the attributes it had, which later steps look
// for under its name, in the source and in the plan.
func (v *variants) copyMeta(node, renamed string) {
	for _, view := range []*graph.Dict{v.st.Meta, v.st.OriginalMeta} {
		if m, ok := view.Lookup(node); ok {
			view.Set(renamed, graph.DeepCopy(m))
		}
	}
}

// renameTogether corrects KW-98: the drawn type belongs to the node, and each
// link to it follows, whatever other metadata says. The metadata does too.
func (v *variants) renameTogether() {
	renamed := &graph.Map[string]{}
	for node := range v.st.Graph.All() {
		if kind := v.ofNode(node); kind != "" && !v.special[graph.TypeOf(node)] {
			_, name, _ := strings.Cut(graph.NoModuleName(node), ".")
			name, _, _ = strings.Cut(name, ".")
			renamed.Set(node, v.newName(node, kind, kind+"."+name))
		}
	}
	for node, name := range renamed.All() {
		if node != name {
			v.st.RenameNode(node, name, false, false)
			v.copyMeta(node, name)
		}
	}
	for node, links := range v.st.Graph.All() {
		updated := graph.NewNames()
		for _, link := range links.All() {
			name, ok := renamed.Lookup(link)
			if !ok {
				name = link
			}
			kind := variantOf(link, enrich.AsMetadata(v.st.Meta.Get(withoutCopyNumber(link))), v.env)
			if (kind != "" && kind != graph.TypeOf(link)) != (name != link) || ok && graph.TypeOf(node) == graph.TypeOf(link) {
				v.st.MarkCorrected(enrich.KW98) // the reference decides otherwise for the link
			}
			updated.AppendNew(name)
		}
		v.st.Graph.Set(node, updated)
	}
}

// ofNode returns the variant type of a node, or "".
func (v *variants) ofNode(node string) string {
	name := withoutCopyNumber(node)
	if !v.ofProvider(name) {
		return ""
	}
	views := &graph.Dict{}
	views.Set("plan", metaOf(v.st.OriginalMeta, name, node))
	views.Set("hcl", metaOf(v.st.Meta, name, node))
	kind := variantOf(node, views, v.env)
	if v.st.Corrects(enrich.KW27) {
		without := v.env
		without.Options.Corrections = without.Options.Corrections.Without(enrich.KW27)
		if variantOf(node, views, without) != kind {
			v.st.MarkCorrected(enrich.KW27)
		}
	}
	return kind
}

// variantOf is check_variant, with "" for none.
func variantOf(node string, metadata *graph.Dict, env enrich.Env) string {
	kind, _ := handlers.CheckVariant(env, node, metadata)
	return kind
}

// metaOf is meta.get(name) or meta.get(node).
func metaOf(meta *graph.Dict, name, node string) graph.Value {
	if m := meta.Get(name); graph.Truthy(m) {
		return m
	}
	return meta.Get(node)
}

func (v *variants) ofProvider(name string) bool {
	plain := graph.NoModuleName(name)
	return slices.ContainsFunc(v.env.Rules.Prefixes(), func(p string) bool {
		return strings.HasPrefix(plain, p)
	})
}

// renameLinks renames the links of a node, which was called node before and is
// called renamed now.
func (v *variants) renameLinks(node, renamed string) {
	// Upstream quirk (KW-99): Azure's and GCP's shared services boxes have other names
	// than these, so the exception for them only works for AWS.
	shared := v.env.Rules.Name + "_group.shared_services"
	if strings.HasPrefix(renamed, v.env.Rules.Name+"_group.shared") {
		return
	}
	for _, link := range v.st.Graph.Get(renamed).Slice() {
		name := withoutCopyNumber(link)
		if !strings.Contains(link, ".") || !v.ofProvider(name) {
			continue
		}
		kind := variantOf(link, enrich.AsMetadata(v.st.Meta.Get(name)), v.env)
		if kind == "" || v.special[graph.TypeOf(link)] {
			continue
		}
		if v.st.Graph.Get(shared).Contains(link) && !strings.Contains(node, "~") {
			continue
		}
		// Upstream quirk (KW-99): this is meant to compare types, but two nodes in
		// modules both start with "module", so links between them stay.
		parts := strings.Split(link, ".")
		if first, _, _ := strings.Cut(node, "."); first == parts[0] {
			continue
		}
		// Upstream quirk (KW-99): for a link into a module this is the module's name,
		// not the resource's.
		variant := v.newName(link, kind, kind+"."+parts[1])
		links := v.st.Graph.Get(renamed).Clone()
		links.Remove(link)
		links.Append(variant)
		v.st.Graph.Set(renamed, links)
		if m, ok := v.st.Meta.Lookup(link); ok {
			v.st.Meta.Set(variant, graph.DeepCopy(m))
		}
	}
}

// withoutCopyNumber cuts a name that ends in "~N" at its first "~".
func withoutCopyNumber(name string) string {
	i := strings.LastIndex(name, "~")
	if i < 0 || i == len(name)-1 {
		return name
	}
	if strings.ContainsFunc(name[i+1:], func(r rune) bool { return !unicode.IsDigit(r) }) {
		return name
	}
	base, _, _ := strings.Cut(name, "~")
	return base
}
