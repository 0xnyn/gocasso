// Package agents draws the agent platforms of Azure and Google Cloud as one
// system: a box around the parts, and links from what runs to what it uses. For
// AWS the reference does it, with its rules for Bedrock AgentCore; it has none
// for the others (its issue #336).
//
// [Draw] runs after step 16. It does nothing unless KW-198 is on.
//
// Allowed imports from this module: enrich, graph, rules.
package agents

import (
	"context"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

type drawing struct {
	st       *enrich.State
	platform *rules.AgentPlatform
	boxes    []string // types
}

// Draw applies the rules of the provider's agent platform.
func Draw(_ context.Context, st *enrich.State, env enrich.Env) error {
	platform := rules.Agents(env.Rules.Name)
	if platform == nil || !st.Corrects(enrich.KW198) {
		return nil
	}
	d := drawing{st: st, platform: platform, boxes: env.Rules.Tables.GroupNodes}
	before := st.Graph.Clone()
	d.ownersFirst()
	d.box()
	if !graph.PyEqual(before.ToValue(), st.Graph.ToValue()) {
		st.MarkCorrected(enrich.KW198)
	}
	return nil
}

// belongs reports whether a node is of one of the types, and of a kind that
// belongs to the platform.
func (d *drawing) belongs(node string, types ...string) bool {
	kind := graph.TypeOf(node)
	if !slices.Contains(types, kind) {
		return false
	}
	kinds := d.platform.Kinds[kind]
	if len(kinds) == 0 {
		return true
	}
	for _, meta := range []*graph.Dict{d.st.OriginalMeta.GetDict(node), d.st.NodeMeta(node)} {
		if value, ok := meta.GetStr("kind"); ok {
			return slices.Contains(kinds, strings.Trim(value, `"`))
		}
	}
	return false
}

// ownersFirst turns the links from parts to their owner. If another part of the
// owner uses a part, as a playbook uses a tool, the owner needs no link to it.
func (d *drawing) ownersFirst() {
	g := d.st.Graph
	parts := map[string][]string{} // by owner
	var owners []string
	for _, node := range g.Keys() {
		want := d.platform.Parts[graph.TypeOf(node)]
		if len(want) == 0 {
			continue
		}
		for _, owner := range g.Get(node).Slice() {
			if !d.belongs(owner, want...) {
				continue
			}
			g.Get(node).Remove(owner)
			g.Get(owner).Remove(node)
			if parts[owner] == nil {
				owners = append(owners, owner)
			}
			parts[owner] = append(parts[owner], node)
		}
	}
	for _, owner := range owners {
		for _, part := range parts[owner] {
			user := d.platform.Models[graph.TypeOf(part)].Type
			for _, other := range parts[owner] {
				if user != "" && graph.TypeOf(other) == user {
					g.Get(other).AppendNew(part)
				}
			}
		}
		for _, part := range parts[owner] {
			used := slices.ContainsFunc(parts[owner], func(other string) bool { return other != part && g.Get(other).Contains(part) })
			if !used {
				g.Get(owner).AppendNew(part)
			}
		}
	}
}

// box puts the members of the platform into a logical group, one for each box
// that they are in, such as a resource group.
func (d *drawing) box() {
	g := d.st.Graph
	var members []string
	for _, node := range g.Keys() {
		if d.belongs(node, d.platform.Members...) {
			members = append(members, node)
		}
	}
	for _, node := range g.Keys() {
		if slices.Contains(d.platform.Optional, graph.TypeOf(node)) &&
			slices.ContainsFunc(members, func(m string) bool { return g.Get(m).Contains(node) }) {
			members = append(members, node)
		}
	}
	// Parts can be missing from the box of their owner, as they do not name it
	// themselves: a deployment has no resource group in the code.
	home := map[string]string{}
	for _, m := range members {
		home[m] = d.around(m)
	}
	for range members { // as far as the longest chain
		for _, m := range members {
			for _, link := range g.Get(m).All() {
				if _, isMember := home[link]; isMember && home[link] == "" && len(d.platform.Parts[graph.TypeOf(link)]) > 0 {
					home[link] = home[m]
				}
			}
		}
	}
	byHome := map[string][]string{}
	var homes []string
	for _, m := range members {
		if byHome[home[m]] == nil {
			homes = append(homes, home[m])
		}
		byHome[home[m]] = append(byHome[home[m]], m)
	}
	slices.Sort(homes)
	for _, outer := range homes {
		inside := byHome[outer]
		isAgent := func(m string) bool { return slices.Contains(d.platform.Agents, graph.TypeOf(m)) }
		if len(inside) < 2 || !slices.ContainsFunc(inside, isAgent) {
			continue
		}
		box := d.platform.Box
		if g.Has(box) { // of another resource group, or the user's own
			a, err := graph.ParseAddress(outer)
			if err != nil || g.Has(box+"_"+a.Name) {
				continue
			}
			box += "_" + a.Name
		}
		if outer != "" {
			for _, m := range inside {
				g.Get(outer).Remove(m)
			}
			g.Get(outer).AppendNew(box)
		}
		g.SetLinks(box, inside...)
		if !d.st.Meta.Has(box) {
			d.st.Meta.Set(box, &graph.Dict{})
		}
	}
}

// around returns the innermost box that lists a node, or "". The box of shared
// services does not count.
func (d *drawing) around(node string) string {
	var found []string
	for box, links := range d.st.Graph.All() {
		if links.Contains(node) && slices.Contains(d.boxes, graph.TypeOf(box)) && !strings.HasSuffix(box, ".shared_services") {
			found = append(found, box)
		}
	}
	for _, box := range found {
		if !slices.ContainsFunc(found, func(other string) bool { return other != box && d.st.Graph.Get(box).Contains(other) }) {
			return box
		}
	}
	return ""
}
