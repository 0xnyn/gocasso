package handlers

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// InsertIntermediateNode is insert_intermediate_node: parent -> child becomes
// parent -> box -> child, where the generator names the box. planMetadataKeys
// are attributes first copied from the plan over the child's own. With
// onePerParent, parents do not share a box; see copyForParents. The defaults are
// true, false and nil.
//
// Upstream quirk (KW-194): a place that the source only names by a data source
// is the text "UNKNOWN" after step 2, and names the box if the plan has no
// attributes for the child, as for a resource that is to be deleted.
//
// Upstream quirk (KW-143): a child without any parent gets a box too, which then has no
// parent either.
func InsertIntermediateNode(st *enrich.State, env enrich.Env, parentPattern, childPattern string, generate Generator,
	createIfMissing, onePerParent bool, planMetadataKeys []string,
) {
	parents := st.NodesLike(parentPattern)
	children := st.NodesLike(childPattern)
	for _, child := range children {
		var childParents []string
		for _, p := range parents {
			if st.Graph.Get(p).Contains(child) {
				childParents = append(childParents, p)
			}
		}
		if len(planMetadataKeys) > 0 {
			if !st.Meta.Has(child) {
				SetMeta(st, child, &graph.Dict{})
			}
			for _, key := range planMetadataKeys {
				if v, ok := planned(st, child, key); ok {
					Meta(st, child).Set(key, v)
				}
			}
		}
		box := generate(child, Meta(st, child))
		if st.Corrects(enrich.KW194) {
			if known := withoutUnresolved(Meta(st, child), planMetadataKeys); known != nil {
				box = generate(child, known)
				st.MarkCorrected(enrich.KW194)
			}
		}
		if env.Rules.Name == "gcp" && st.Corrects(enrich.KW142) {
			if known := knownPlaces(Meta(st, child)); known != nil {
				if name := generate(child, known); name != box {
					box = name
					st.MarkCorrected(enrich.KW142)
				}
			}
		}
		if onePerParent {
			box = copyForParents(st, box, childParents, parents)
		}
		if createIfMissing && !st.Graph.Has(box) {
			st.Graph.SetLinks(box)
			meta := CopyMeta(st, child)
			for _, attribute := range env.Common.Tables.ClearedCountAttributes {
				meta.Delete(attribute)
			}
			SetMeta(st, box, meta)
		}
		for _, parent := range childParents {
			st.RemoveLink(parent, child)
			Links(st, parent).AppendNew(box)
		}
		Links(st, box).AppendNew(child)
	}
}

// planned is an attribute of a node in the plan's metadata, by "key in plan"
// and plan[key], for a plan that need not be a dict.
func planned(st *enrich.State, node, key string) (graph.Value, bool) {
	entry := st.OriginalMeta.Get(node)
	if !graph.Truthy(entry) {
		return nil, false
	}
	found := false
	switch plan := entry.(type) {
	case *graph.Dict:
		return plan.Lookup(key)
	case graph.Str:
		found = strings.Contains(string(plan), key)
	case *graph.List:
		found = plan.Contains(graph.Str(key))
	default:
		found = true // "in" fails already
	}
	if found {
		Raise("the plan's metadata of %q is %.80s, not a dict", node, graph.PyRepr(entry))
	}
	return nil, false
}

// copyForParents is _copy_for_parents: the copy of a box that belongs to exactly
// the given parents or to none yet, or the name of a new copy.
func copyForParents(st *enrich.State, name string, childParents, parents []string) string {
	if len(childParents) == 0 || !st.Graph.Has(name) {
		return name
	}
	base, _, _ := strings.Cut(name, "~")
	var copies []string
	for node := range st.Graph.All() {
		if start, _, _ := strings.Cut(node, "~"); start == base {
			copies = append(copies, node)
		}
	}
	wanted := map[string]bool{}
	for _, p := range childParents {
		wanted[p] = true
	}
	others := slices.DeleteFunc(slices.Clone(copies), func(c string) bool { return c == name })
	slices.Sort(others)
	for _, candidate := range append([]string{name}, others...) {
		owners := map[string]bool{}
		for _, p := range parents {
			if st.Graph.Get(p).Contains(candidate) {
				owners[p] = true
			}
		}
		if len(owners) == 0 || maps.Equal(owners, wanted) {
			return candidate
		}
	}
	highest, found := 1, false
	for _, c := range copies {
		parts := strings.Split(c, "~")
		if len(parts) < 2 {
			continue
		}
		if n, ok := ParseDigits(parts[1]); ok && parts[1][0] != '-' && parts[1][0] != '+' && (!found || n > highest) {
			highest, found = n, true
		}
	}
	return fmt.Sprintf("%s~%d", base, highest+1)
}

// zoneName is the name of a zone of Google Cloud, with its region.
var zoneName = regexp.MustCompile(`^([a-z]+-[a-z]+\d+)-[a-z]$`)

// knownPlaces returns a copy of the attributes without a region, zone or
// location that is null or only known after apply, and with the region of a
// location that is a zone; or nil if there is nothing to change. It is the
// correction of KW-142.
func knownPlaces(meta *graph.Dict) *graph.Dict {
	known := meta.DeepCopy()
	changed := false
	for _, key := range []string{"region", "zone", "location"} {
		v, ok := known.Lookup(key)
		if _, marker := v.(graph.Bool); ok && (v == nil || marker || v == graph.Value(graph.Str("True"))) {
			known.Delete(key)
			changed = true
		}
	}
	location, _ := known.GetStr("location")
	if m := zoneName.FindStringSubmatch(location); m != nil && !graph.Truthy(known.Get("region")) {
		known.Set("region", graph.Str(m[1]))
		changed = true
	}
	if !changed {
		return nil
	}
	return known
}

// withoutUnresolved returns a copy of the attributes without those of the keys
// that step 2 could not resolve, or nil if there are none.
func withoutUnresolved(meta *graph.Dict, keys []string) *graph.Dict {
	var known *graph.Dict
	for _, key := range keys {
		text, _ := meta.GetStr(key)
		if !strings.Contains(text, `"UNKNOWN"`) && !strings.Contains(text, "${") {
			continue
		}
		if known == nil {
			known = meta.DeepCopy()
		}
		known.Delete(key)
	}
	return known
}
