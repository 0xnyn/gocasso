package relations

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// disambiguateInstances is _disambiguate_instances: of several for_each
// instances of one resource it keeps the one that is meant. If that cannot be
// told it keeps all when the value lists them all, else none, with a warning.
//
// Upstream quirk (KW-86): instances are grouped by the name without any key, module
// keys included, so the same resource in two instances of a module is a group.
func (s *scanner) disambiguateInstances(matching []string, source string, path []graph.Value) []string {
	if len(matching) < 2 {
		return matching
	}
	var groups graph.Graph
	for _, n := range matching {
		groups.SetDefault(graph.InstanceBase(n), graph.NewNames()).Append(n)
	}
	var narrowed []string
	for base, group := range groups.All() {
		candidates := group.Slice()
		keyed := slices.ContainsFunc(candidates, func(n string) bool { return foreachKey(n) != "" })
		if len(candidates) == 1 || !keyed {
			narrowed = append(narrowed, candidates...)
			continue
		}
		if winner := s.identifyInstance(candidates, source); winner != "" {
			narrowed = append(narrowed, winner)
			continue
		}
		expression := graph.PyStr(path[len(path)-1])
		if strings.Contains(expression, "[*]") || iteratesEveryInstance(expression, base) {
			narrowed = append(narrowed, candidates...)
			continue
		}
		s.recordAmbiguous(source, base, len(candidates))
	}
	return narrowed
}

// foreachKey is _foreach_key. An empty key counts as none, as it does for the
// callers in the original.
func foreachKey(node string) string {
	key, _ := graph.ForeachKey(node)
	return key
}

// recordAmbiguous is _record_ambiguous_instance.
func (s *scanner) recordAmbiguous(source, base string, n int) {
	record := fmt.Sprintf("%s -> %s (%d instances, none identifiable)", source, base, n)
	if s.AmbiguousRefs == nil {
		s.AmbiguousRefs = graph.NewList()
	}
	if s.AmbiguousRefs.Contains(graph.Str(record)) {
		return
	}
	s.AmbiguousRefs.Append(graph.Str(record))
	s.env.Warnf(stepName, "ambiguous for_each reference, connection omitted: %s", record)
}

// identifyInstance is _identify_instance: the one candidate that the source
// refers to, or "". Four rules are tried; each must single out one candidate.
//
// Upstream quirk (KW-86): all attributes of the source are searched, not only the one
// that holds the reference.
func (s *scanner) identifyInstance(candidates []string, source string) string {
	var texts, values []string // all strings, and the resolved ones
	for path := range leafPaths(s.resolvedMeta(source)) {
		if text, ok := path[len(path)-1].(graph.Str); ok {
			texts = append(texts, string(text))
			if isConcrete(text) {
				values = append(values, string(text))
			}
		}
	}
	sourceKey := foreachKey(source)
	metas := make([]*graph.Dict, len(candidates))
	for i, c := range candidates {
		metas[i] = s.resolvedMeta(c)
	}
	rules := []func(i int) bool{
		// The address of the instance occurs in an expression.
		func(i int) bool {
			address := beforeCopy(candidates[i])
			return slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(t, address) })
		},
		// An identifier of the instance is one of the values, or the parent
		// path of one, as with Azure and GCP ids.
		func(i int) bool {
			return slices.ContainsFunc([]string{"id", "arn", "self_link"}, func(attribute string) bool {
				id := metas[i].Get(attribute)
				return isConcrete(id) && slices.ContainsFunc(values, func(v string) bool {
					return v == graph.PyStr(id) || strings.HasPrefix(v, graph.PyStr(id)+"/")
				})
			})
		},
		// Its name is one of the values.
		func(i int) bool {
			name := metas[i].Get("name")
			return isConcrete(name) && slices.Contains(values, graph.PyStr(name))
		},
		// Its key is the source's, or the first part of it.
		func(i int) bool {
			key := foreachKey(candidates[i])
			if key == "" || sourceKey == "" {
				return false
			}
			rest, ok := strings.CutPrefix(sourceKey, key)
			return ok && (rest == "" || strings.ContainsRune(".-/", rune(rest[0])))
		},
	}
	for _, matches := range rules {
		winner, n := "", 0
		for i, c := range candidates {
			if matches(i) {
				winner = c
				n++
			}
		}
		if n == 1 {
			return winner
		}
	}
	return ""
}

// resolvedMeta is _resolved_metadata: a node's metadata, with the values that
// the plan knows in place of expressions. It may be the stored dict itself.
func (s *scanner) resolvedMeta(node string) *graph.Dict {
	view := func(store *graph.Dict) *graph.Dict {
		if d := store.GetDict(node); d.Len() > 0 {
			return d
		}
		return store.GetDict(beforeCopy(node))
	}
	source, plan := view(s.Meta), view(s.OriginalMeta)
	if plan.Len() == 0 {
		return source
	}
	merged := &graph.Dict{}
	for attribute, v := range source.All() {
		merged.Set(attribute, v)
	}
	for attribute, v := range plan.All() {
		if isConcrete(v) || !merged.Has(attribute) {
			merged.Set(attribute, v)
		}
	}
	return merged
}

// isConcrete is _is_concrete: whether v is a string that is not empty, an
// expression, or the text of an unknown value.
func isConcrete(v graph.Value) bool {
	s, ok := v.(graph.Str)
	if !ok || strings.Contains(string(s), "${") {
		return false
	}
	text := graph.PyStrip(strings.Trim(graph.PyStrip(string(s)), `"'`))
	return text != "" && text != "True"
}

// iteratesEveryInstance is _iterates_every_instance: whether a for expression
// loops over the whole resource, as in [for s in aws_subnet.this : s.id].
//
// The original's pattern is
//
//	\bfor\b[^\]]*?\bin\s+(?:module\.\w+\.)*NAME\s*[:\]]
//
// RE2's \b only knows ASCII, so the characters next to the words are matched
// instead; between "for" and "in" there is at least one, which may serve both.
func iteratesEveryInstance(expression, base string) bool {
	const separator = `[^` + pyWord + `\]]`
	pattern := `(?:\A|[^` + pyWord + `])for` + separator + `(?:[^\]]*` + separator + `)?in` + pySpace + `+` +
		`(?:module\.[` + pyWord + `]+\.)*` + regexp.QuoteMeta(graph.NoModuleName(base)) + pySpace + `*[:\]]`
	return regexp.MustCompile(pattern).MatchString(expression)
}
