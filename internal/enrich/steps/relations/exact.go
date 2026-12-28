package relations

import (
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The corrected search for references: by address instead of by text. Three
// corrections share it, and each can be switched off alone:
//
//   - KW-10: a reference is to the resource it names, not to every node whose
//     name contains it.
//   - KW-11: names are read to their end, hyphens included.
//   - KW-81: each reference is looked up with its own index; one index does not
//     change how the others are read.

// search says which corrections of the search apply.
type search struct{ exact, whole, indexed bool }

func (s *scanner) search() search {
	return search{exact: s.Corrects(enrich.KW10), whole: s.Corrects(enrich.KW11), indexed: s.Corrects(enrich.KW81)}
}

// matchingResources is findMatchingResources with the corrections that apply.
func (s *scanner) matchingResources(param, source string) []string {
	faithful := findMatchingResources(param, s.nodes, source)
	how := s.search()
	if how == (search{}) {
		return faithful
	}
	matching := s.exactMatches(param, source, how)
	if sameNames(faithful, matching) {
		return matching
	}
	for _, c := range []struct {
		id      enrich.Correction
		on      bool
		without search
	}{
		{enrich.KW10, how.exact, search{false, how.whole, how.indexed}},
		{enrich.KW11, how.whole, search{how.exact, false, how.indexed}},
		{enrich.KW81, how.indexed, search{how.exact, how.whole, false}},
	} {
		if c.on && !sameNames(s.exactMatches(param, source, c.without), matching) {
			s.MarkCorrected(c.id)
		}
	}
	return matching
}

func sameNames(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

func (s *scanner) exactMatches(param, source string, how search) []string {
	if how == (search{}) {
		return findMatchingResources(param, s.nodes, source)
	}
	param = strings.ReplaceAll(param, "[count.index]", "")
	if !how.indexed && countIndex.MatchString(param) && !strings.Contains(param, "[*]") {
		return findIndexedResources(param, s.nodes, source)
	}
	var matching []string
	for _, ref := range graph.References(param) {
		if cut, _, found := strings.Cut(ref.Name, "-"); found && !how.whole {
			ref.Name, ref.Key = cut, graph.InstanceKey{}
		}
		if !how.indexed {
			ref.Key = graph.InstanceKey{}
		}
		for _, n := range s.nodesOf(ref, source, how.exact) {
			if !slices.Contains(matching, n) {
				matching = append(matching, n)
			}
		}
	}
	return matching
}

// nodesOf returns the nodes that a reference in the attributes of source is to.
//
// A plain reference means the source's own module instance. If that has no such
// resource, the text came from elsewhere: step 2 puts the value of a module's
// output in place of the output, without saying whose it is. Then the resources
// of that name in other modules are taken.
func (s *scanner) nodesOf(ref graph.Reference, source string, exact bool) []string {
	var named []string
	bare := ref.Type + "." + ref.Name
	for _, n := range s.nodes {
		if exact {
			a, err := graph.ParseAddress(n)
			if err != nil || a.Type != ref.Type || a.Name != ref.Name {
				continue
			}
		} else if !strings.Contains(n, bare) {
			continue
		}
		if !slices.Contains(named, n) {
			named = append(named, n)
		}
	}
	scope := graph.ModuleAddress(source)
	inModule := func(matches func(module string) bool) []string {
		return slices.DeleteFunc(slices.Clone(named), func(n string) bool { return !matches(graph.ModuleAddress(n)) })
	}
	var tiers [][]string
	if len(ref.Module) == 0 {
		tiers = [][]string{inModule(func(m string) bool { return m == scope }), named}
	} else {
		path := ref.ModulePath()
		tiers = [][]string{
			inModule(func(m string) bool { return sameModule(m, path) }),
			inModule(func(m string) bool { return scope != "" && sameModule(m, scope+"."+path) }),
			inModule(func(m string) bool { return strings.HasSuffix(withoutKeys(m), "."+withoutKeys(path)) }),
		}
	}
	for _, tier := range tiers {
		if len(tier) > 0 {
			return s.withKey(tier, ref.Key)
		}
	}
	return nil
}

// withKey returns the instances with a key, or all if there is no key or no
// instance has it, as when the resource has no count any more.
func (s *scanner) withKey(nodes []string, key graph.InstanceKey) []string {
	if key.Kind == graph.NoKey {
		return nodes
	}
	keyed := slices.DeleteFunc(slices.Clone(nodes), func(n string) bool { return !hasKey(n, key) })
	if len(keyed) == 0 {
		return nodes
	}
	return keyed
}

func hasKey(node string, key graph.InstanceKey) bool {
	a, err := graph.ParseAddress(node)
	return err == nil && a.Key.String() == key.String()
}

// sameModule compares two module paths. One without keys stands for all
// instances.
func sameModule(module, path string) bool {
	return module == path || withoutKeys(path) == path && withoutKeys(module) == path
}

func withoutKeys(path string) string { return graph.RemoveBracketsAndNumbers(path) }

// namedWithIndex reports whether a text refers to a node by its own index, as
// aws_subnet.s[1] does.
func namedWithIndex(param, node string) bool {
	a, err := graph.ParseAddress(node)
	if err != nil || a.Key.Kind == graph.NoKey {
		return false
	}
	return slices.ContainsFunc(graph.References(param), func(r graph.Reference) bool {
		return r.Type == a.Type && r.Name == a.Name && r.Key.String() == a.Key.String()
	})
}

// takers returns those of the resources of a module that use one of the
// arguments of its call: their block mentions the variable, directly, through
// locals of the module, or through the arguments of a module further inside.
//
// This is the correction of KW-14. A resource whose block is not in the source
// takes nothing.
func (s *scanner) takers(origins []string, module string, arguments []string) []string {
	return slices.DeleteFunc(slices.Clone(origins), func(origin string) bool {
		variables := arguments
		a, err := graph.ParseAddress(origin)
		if err != nil {
			return true
		}
		for i, step := range a.Module {
			if i == 0 {
				continue // the call that the arguments are of
			}
			variables = s.passedOn(a.Module[i-1].Name, step.Name, variables)
		}
		inner := module
		if len(a.Module) > 0 {
			inner = a.Module[len(a.Module)-1].Name
		}
		return !s.mentions(s.blockText(origin), inner, variables)
	})
}

// passedOn returns the arguments of calls of a module that mention one of the
// variables of the module outside.
func (s *scanner) passedOn(outer, module string, variables []string) []string {
	var passed []string
	for _, calls := range s.Modules.All() {
		list, _ := calls.(*graph.List)
		for _, item := range items(list) {
			call, _ := item.(*graph.Dict)
			for argument, v := range call.GetDict(module).All() {
				if s.mentions(graph.PyStr(v), outer, variables) && !slices.Contains(passed, argument) {
					passed = append(passed, argument)
				}
			}
		}
	}
	return passed
}

// mentions reports whether a text in a module uses one of its variables,
// directly or through its locals.
func (s *scanner) mentions(text, module string, variables []string) bool {
	uses := func(text, kind, name string) bool {
		return regexp.MustCompile(`(?:\A|[^` + pyWord + `.\-])` + kind + `\.` + regexp.QuoteMeta(name) +
			`(?:\z|[^` + pyWord + `\-])`).MatchString(text)
	}
	seen := map[string]bool{}
	var search func(text string) bool
	search = func(text string) bool {
		if slices.ContainsFunc(variables, func(v string) bool { return uses(text, "var", v) }) {
			return true
		}
		for name, v := range s.Locals.GetDict(module).All() {
			if !seen[name] && uses(text, "local", name) {
				seen[name] = true
				if search(graph.PyStr(v)) {
					return true
				}
			}
		}
		return false
	}
	return text != "" && search(text)
}

// blockText returns the source of a resource as text, or "".
func (s *scanner) blockText(node string) string {
	kind := graph.TypeOf(node)
	name := graph.WithoutOwnIndex(node)
	bare := name[strings.LastIndex(name, ".")+1:]
	if strings.HasPrefix(name, "module.") {
		bare = withoutKeys(name)
	}
	for _, blocks := range s.Resources.All() {
		list, _ := blocks.(*graph.List)
		for _, item := range items(list) {
			block, _ := item.(*graph.Dict)
			for key, v := range block.GetDict(kind).All() {
				if withoutKeys(key) == bare {
					return graph.PyStr(v)
				}
			}
		}
	}
	return ""
}

// argumentsWith returns the arguments of a module call that hold a text.
func argumentsWith(arguments *graph.Dict, text string) []string {
	var found []string
	for name, v := range arguments.All() {
		if strings.Contains(graph.PyStr(v), text) {
			found = append(found, name)
		}
	}
	return found
}
