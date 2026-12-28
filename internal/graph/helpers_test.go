package graph

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const helperFixture = "internal/graph/testdata/helpers.json.gz"

// TestHelpersMatchPython runs every ported helper on every node name in the
// corpus, on every metadata text with an expression in it, and on two graphs of
// each golden case, and compares with what the Python original returned.
func TestHelpersMatchPython(t *testing.T) {
	t.Parallel()
	checkHelpers(t, repoRoot)
}

func str(f func(string) string) func(string) Value {
	return func(s string) Value { return Str(f(s)) }
}

func strs(names []string) Value { return NewStrList(names...) }

func foreachKey(s string) Value {
	if key, ok := ForeachKey(s); ok {
		return Str(key)
	}
	return nil
}

func byName() map[string]func(string) Value {
	return map[string]func(string) Value{
		"_address_parts":               func(s string) Value { return strs(AddressParts(s)) },
		"get_no_module_name":           str(NoModuleName),
		"module_address":               str(ModuleAddress),
		"has_own_index":                func(s string) Value { return Bool(HasOwnIndex(s)) },
		"without_own_index":            str(WithoutOwnIndex),
		"get_no_module_no_number_name": str(NoModuleNoNumberName),
		"remove_brackets_and_numbers":  str(RemoveBracketsAndNumbers),
		"remove_numbered_suffix":       str(RemoveNumberedSuffix),
		"_innermost_module_name":       str(InnermostModuleName),
		"_hcl_resource_name":           str(HCLResourceName),
		"_foreach_key_words":           str(ForeachKeyWords),
		"public_name":                  str(PublicName),
		"internal_name":                str(InternalName),
		"_base_address":                str(BaseAddress),
		"_normalize_for_gvid_match":    str(InstanceBase),
		"_instance_base":               str(InstanceBase),
		"_foreach_key":                 foreachKey,
		"_base_resource":               str(RemoveNumberedSuffix),
		"get_provider_for_resource":    func(s string) Value { return Str(ProviderForResource(s)) },
		"get_graph_node_provider":      func(s string) Value { return Str(ProviderForNode(s)) },
		"check_for_domain":             func(s string) Value { return Bool(CheckForDomain(s)) },
	}
}

func byText() map[string]func(string) Value {
	return map[string]func(string) Value{
		"extract_terraform_resource": func(s string) Value { return strs(ExtractTerraformResource(s)) },
		"remove_terraform_functions": str(RemoveTerraformFunctions),
		"cleanup":                    str(Cleanup),
		"cleanup_curlies":            str(CleanupCurlies),
		"strip_var_curlies":          str(StripVarCurlies),
		"check_for_domain":           func(s string) Value { return Bool(CheckForDomain(s)) },
		"find_between(${,})":         func(s string) Value { return Str(FindBetween(s, "${", "}")) },
		"find_between((,))":          func(s string) Value { return Str(FindBetween(s, "(", ")")) },
		"find_between(var., )":       func(s string) Value { return Str(FindBetween(s, "var.", " ")) },
		"find_nth(.,3)":              func(s string) Value { return Int(FindNth(s, ".", 3)) },
	}
}

func checkHelpers(t *testing.T, root string) {
	t.Helper()
	fixture := decodeFixture(t, root, helperFixture)
	compared := checkStrings(t, fixture.GetList("names"), fixture.GetDict("by_name"), byName())
	compared += checkStrings(t, fixture.GetList("texts"), fixture.GetDict("by_text"), byText())
	for _, g := range fixture.GetList("graphs").Items {
		compared += checkGraphCalls(t, g.(*Dict))
	}
	t.Logf("%d results compared", compared)
	if compared < 60000 {
		t.Errorf("only %d results compared", compared)
	}
}

func checkStrings(t *testing.T, inputs *List, recorded *Dict, helpers map[string]func(string) Value) int {
	t.Helper()
	if recorded.Len() != len(helpers) {
		t.Errorf("%d helpers recorded, %d tested", recorded.Len(), len(helpers))
	}
	n := 0
	for name, helper := range helpers {
		for i, want := range recorded.GetList(name).Items {
			in := string(inputs.Items[i].(Str))
			if want == nil && in == "" && name != "_foreach_key" {
				want = Str("") // the original returns None for "" in places
			}
			if raised(want) {
				want = Str(in) // documented: the name unchanged
			}
			if got := helper(in); !PyEqual(got, want) {
				t.Errorf("%s(%q) = %s, want %s", name, in, PyRepr(got), PyRepr(want))
			}
			n++
		}
	}
	return n
}

func raised(v Value) bool {
	d, ok := v.(*Dict)
	return ok && d.Has("raises")
}

// stateAfter returns a key of the oracle's state after a step: from the last
// step file that has it, else from the input.
func stateAfter(t *testing.T, golden string, step int, key string) *Dict {
	t.Helper()
	dir := filepath.Join(repoRoot, "testdata/golden", golden)
	for ; step >= 0; step-- {
		files, err := filepath.Glob(filepath.Join(dir, "steps", fmt.Sprintf("%02d-*.json", step)))
		if err != nil || len(files) != 1 {
			t.Fatalf("%s: step %d: %d files, %v", golden, step, len(files), err)
		}
		state := mustDecode(t, read(t, files[0])).(*Dict).GetDict("state")
		if d := state.GetDict(key); d != nil {
			return d
		}
	}
	return mustDecode(t, read(t, filepath.Join(dir, "input.tfdata.json"))).(*Dict).GetDict(key)
}

func checkGraphCalls(t *testing.T, recorded *Dict) int {
	t.Helper()
	golden, _ := recorded.GetStr("case")
	step := int(recorded.Get("step").(Int))
	g, err := FromValue(stateAfter(t, golden, step, "graphdict"))
	if err != nil {
		t.Fatal(err)
	}
	meta := stateAfter(t, golden, step, "meta_data")
	nodes := g.Keys()
	for _, links := range g.All() {
		nodes = append(nodes, links.Slice()...)
	}
	calls := recorded.GetList("calls").Items
	for _, c := range calls {
		call := c.(*List).Items
		name := string(call[0].(Str))
		var args []string
		for _, a := range call[1].(*List).Items {
			args = append(args, string(a.(Str)))
		}
		want := call[2]
		if raised(want) {
			if name != "list_of_parents" || args[0] != "" {
				t.Errorf("%s step %d: %s(%q) raises in Python", golden, step, name, args)
			}
			want = NewList() // documented: nothing is found
		}
		if got := callGraphHelper(t, name, args, g, meta, nodes); PyRepr(got) != PyRepr(want) {
			t.Errorf("%s step %d: %s(%q)\n got %s\nwant %s", golden, step, name, args, PyRepr(got), PyRepr(want))
		}
	}
	return len(calls)
}

// callGraphHelper calls the port of a helper and returns the result in the
// original's shape.
func callGraphHelper(t *testing.T, name string, args []string, g *Graph, meta *Dict, nodes []string) Value {
	t.Helper()
	arg := ""
	if len(args) > 0 {
		arg = args[0]
	}
	switch name {
	case "list_of_parents":
		return strs(ListOfParents(g, arg, false))
	case "list_of_parents exact":
		return strs(ListOfParents(g, arg, true))
	case "list_of_parents metadata":
		return strs(ListOfParentsIn(meta, arg, false))
	case "list_of_parent_nodes":
		return strs(ListOfParentNodes(g, args))
	case "list_of_dictkeys_containing":
		return strs(KeysContaining(&g.Map, arg))
	case "find_resource_references":
		return FindResourceReferences(g, arg).ToValue()
	case "find_resource_containing":
		if found, ok := FindResourceContaining(nodes, arg); ok {
			return Str(found)
		}
		return Bool(false)
	case "find_all_resources_containing":
		if found := FindAllResourcesContaining(nodes, arg); found != nil {
			return strs(found)
		}
		return Bool(false)
	case "remove_all_items":
		return strs(RemoveAllItems(nodes, arg))
	case "_instance_count":
		return Int(InstanceCount(arg, g))
	case "find_common_elements":
		l := NewList()
		for _, c := range FindCommonElements(g, arg) {
			l.Append(NewStrList(c.Key1, c.Key2, c.Element))
		}
		return l
	case "check_list_for_dash":
		return Bool(CheckListForDash(args))
	case "unique_services":
		return strs(UniqueServices(nodes))
	case "find_shared_security_groups":
		return strs(FindSharedSecurityGroups(g))
	case "find_circular_refs":
		l := NewList()
		for _, c := range FindCircularRefs(g) {
			l.Append(NewStrList(c[:]...))
		}
		return l
	case "process_graphdict":
		return WithoutModules(g).ToValue()
	case "mutual_pairs":
		return sortedPairs(MutualPairs(g))
	case "sort_graphdict":
		l := NewList()
		for node, links := range SortGraph(g.Clone()).All() {
			l.Append(NewList(Str(node), strs(links.Slice())))
		}
		return l
	default:
		t.Fatalf("no Go helper for %s", name)
		return nil
	}
}

func sortedPairs(pairs *Set) Value {
	var texts [][]string
	for _, p := range pairs.Items() {
		var pair []string
		for _, n := range p.(*Set).Items() {
			pair = append(pair, string(n.(Str)))
		}
		slices.Sort(pair)
		texts = append(texts, pair)
	}
	slices.SortFunc(texts, slices.Compare)
	l := NewList()
	for _, p := range texts {
		l.Append(strs(p))
	}
	return l
}

// Where a target with ".*" is not listed literally, its "*" goes for all nodes
// that follow, and the search is by prefix from then on.
func TestListOfParentsWildcard(t *testing.T) {
	t.Parallel()
	g := NewGraph()
	g.SetLinks("a", "aws_lb.*")
	g.SetLinks("b", "aws_lb.x")
	g.SetLinks("c", "aws_lb.*")
	g.SetLinks("d", "aws_lb_listener.x")
	if got := strings.Join(ListOfParents(g, "aws_lb.*", false), ""); got != "abc" {
		t.Errorf("parents = %s, want abc", got)
	}
}
