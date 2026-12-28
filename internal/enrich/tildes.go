package enrich

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// HideTildes is the correction of KW-112; without it, or without a "~" in a
// for_each key, it does nothing. The steps number copies as x~1 and find the
// number by its "~" in a hundred places, so a "~" in a key is replaced by a
// character like it that the state does not have, wherever the key is. [Finish]
// puts it back.
func HideTildes(_ context.Context, st *State, _ Env) error {
	if !st.Corrects(KW112) || st.OriginalGraph == nil {
		return nil
	}
	var keys []string
	for node := range st.OriginalGraph.All() {
		a, err := graph.ParseAddress(node)
		if err != nil {
			continue
		}
		for _, k := range append(moduleKeys(a), a.Key, a.Echo) {
			if !strings.Contains(k.Str, "~") {
				continue
			}
			keys = append(keys, k.String()) // with its brackets, and escaped
			if !strings.HasPrefix(k.Str, "~") {
				keys = append(keys, k.Str) // in the source and the plan
			}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	text := graph.PyRepr(st.Dict())
	for _, stand := range []string{"∼", "〜", "⁓", "∿"} {
		if strings.Contains(text, stand) {
			continue
		}
		// Long keys first: one can be a part of another.
		slices.SortFunc(keys, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
		var pairs []string
		for _, k := range slices.Compact(keys) {
			pairs = append(pairs, k, strings.ReplaceAll(k, "~", stand))
		}
		st.MarkCorrected(KW112)
		st.corrections.tilde = stand
		return st.replaceText(strings.NewReplacer(pairs...))
	}
	return nil // a key with all of them is no key that anybody has
}

func moduleKeys(a graph.Address) []graph.InstanceKey {
	var keys []graph.InstanceKey
	for _, step := range a.Module {
		keys = append(keys, step.Key)
	}
	return keys
}

// showTildes undoes [HideTildes].
func (s *State) showTildes() {
	stand := s.corrections.tilde
	if stand == "" {
		return
	}
	s.corrections.tilde = ""
	back := strings.NewReplacer(stand, "~")
	if err := s.replaceText(back); err != nil {
		panic("enrich: put back tildes: " + err.Error()) // the values keep their types
	}
	s.renameRoutes(back.Replace)
	for node, refs := range s.corrections.references {
		for i := range refs {
			refs[i].Key.Str = back.Replace(refs[i].Key.Str)
			for j := range refs[i].Module {
				refs[i].Module[j].Key.Str = back.Replace(refs[i].Module[j].Key.Str)
			}
		}
		if name := back.Replace(node); name != node {
			delete(s.corrections.references, node)
			s.corrections.references[name] = refs
		}
	}
}

// replaceText replaces text in every string of the state.
func (s *State) replaceText(r *strings.Replacer) error {
	replaced, err := FromDict(replaceIn(s.Dict(), r).(*graph.Dict))
	if err != nil {
		return err
	}
	replaced.InheritCorrections(s)
	*s = *replaced
	return nil
}

func replaceIn(v graph.Value, r *strings.Replacer) graph.Value {
	switch v := v.(type) {
	case graph.Str:
		return graph.Str(r.Replace(string(v)))
	case *graph.List:
		out := graph.NewList()
		for _, item := range v.Items {
			out.Append(replaceIn(item, r))
		}
		return out
	case *graph.Dict:
		out := &graph.Dict{}
		for key, item := range v.All() {
			out.Set(r.Replace(key), replaceIn(item, r))
		}
		return out
	case *graph.Set:
		out := graph.NewSet()
		for _, item := range v.Items() {
			out.Add(replaceIn(item, r))
		}
		return out
	}
	return v
}
