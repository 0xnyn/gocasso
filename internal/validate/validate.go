package validate

import (
	_ "embed"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Report is the result of checking a graph file.
type Report struct {
	// Errors say why the graph cannot be drawn. If there are any, nothing else
	// was checked.
	Errors []string
	// Warnings point out what will draw differently from what was probably
	// meant.
	Warnings []string
	// Nodes and Edges count what the graph holds; only without Errors.
	Nodes, Edges int
}

// OK reports whether the graph can be drawn.
func (r Report) OK() bool { return len(r.Errors) == 0 }

// Text returns the report as lines, exactly as the reference's script prints
// it.
func (r Report) Text() string {
	var b strings.Builder
	for _, e := range r.Errors {
		b.WriteString(e + "\n")
	}
	if !r.OK() {
		return b.String()
	}
	for _, w := range r.Warnings {
		b.WriteString("WARNING: " + w + "\n")
	}
	fmt.Fprintf(&b, "OK: %d nodes, %d edges\n", r.Nodes, r.Edges)
	return b.String()
}

// Graph checks the content of a graph file, as decoded by [graph.DecodeJSON]:
// the file as written, before [graph.LoadFile] adds or renames anything.
//
// It differs from the reference's script in two cases. A target that is itself
// a list or an object is reported as a bad address, where the script crashes.
// And of suggestions that fit equally well, the script shows them in an order
// that changes from run to run; here it is alphabetical.
//
// It also warns of boxes that contain each other, last, which the script does
// not, and does not warn of arrows from shared services that are drawn here and
// not in the reference (KW-56). It accepts "$schema" and the envelope of [graph.FileContent].
//
// A target that is listed twice is a warning and not an error: it draws as one,
// and files that TerraVision itself exports have some.
func Graph(v graph.Value) Report {
	content, err := graph.FileContent(v)
	if err != nil {
		return Report{Errors: []string{"Bad graph file: " + err.Error() + "."}}
	}
	single, repeated := withoutRepeats(content)
	r := check(single, true)
	if r.OK() {
		r.Warnings = append(repeated, r.Warnings...)
	}
	return r
}

// Repeated returns the errors about nodes that a file has more than once, from
// what [graph.DecodeJSONKeys] found: a decoder keeps the last of them, and the
// links of the others are gone.
func Repeated(keys []graph.RepeatedKey) []string {
	var errs []string
	for _, k := range keys {
		if k.Object == "" || k.Object == "graph" {
			errs = append(errs, fmt.Sprintf("%s is there more than once: a node has one list, with all that it links to or contains.", k.Key))
		}
	}
	return errs
}

// Structure returns what [Graph] says of the form of a file, without the advice
// on how it draws: the errors, or the warnings about targets listed twice. What
// has errors is not to be loaded.
func Structure(v graph.Value) (errors, warnings []string) {
	content, err := graph.FileContent(v)
	if err != nil {
		return []string{"Bad graph file: " + err.Error() + "."}, nil
	}
	single, repeated := withoutRepeats(content)
	if errs := structure(single); len(errs) > 0 {
		return errs, nil
	}
	return nil, repeated
}

// withoutRepeats returns a graph with each target of a node once, and a warning
// for each node that had one twice.
func withoutRepeats(v graph.Value) (graph.Value, []string) {
	file, ok := v.(*graph.Dict)
	if !ok {
		return v, nil
	}
	var warnings []string
	out := &graph.Dict{}
	for node, targets := range file.All() {
		if l, ok := targets.(*graph.List); ok {
			if once := distinct(l.Items); len(once) < len(l.Items) {
				warnings = append(warnings, fmt.Sprintf("%s lists a target more than once; it is drawn once.", node))
				targets = graph.NewList(once...)
			}
		}
		out.Set(node, targets)
	}
	return out, warnings
}

// distinct returns each item once. Items that are no texts are errors whatever
// they equal, so of very many of them no two are compared.
func distinct(items []graph.Value) []graph.Value {
	texts := 0
	for _, x := range items {
		if _, ok := x.(graph.Str); ok {
			texts++
		}
	}
	if len(items)-texts > 1000 {
		return items
	}
	return graph.NewSet(items...).Items()
}

// check is Graph, or without more what the reference's script finds.
func check(v graph.Value, more bool) Report {
	if errs := structure(v); len(errs) > 0 {
		return Report{Errors: errs}
	}
	g, err := graph.FromValue(v)
	if err != nil { // cannot happen: structure checked the shape
		return Report{Errors: []string{err.Error()}}
	}
	return Report{
		Warnings: warnings(g, more),
		Nodes:    len(nodesOf(g)),
		Edges:    g.EdgeCount(),
	}
}

// Python's $ also matches before a final newline, so an address may end in one.
var (
	address = regexp.MustCompile(`^(module\.[A-Za-z0-9_-]+(\[[^\]]+\])?\.)*` +
		`[a-z][a-z0-9_]*\.[A-Za-z0-9_-]+(\[[^\]]+\])*(~[0-9]+)?\n?\z`)
	modulePath   = regexp.MustCompile(`^(module\.[A-Za-z0-9_-]+(\[[^\]]+\])?\.)+`)
	keyOrCopy    = regexp.MustCompile(`(?:\[[^\]]*\])+|~[0-9]+(\n?)\z`)
	keysAndCopy  = regexp.MustCompile(`(?:\[[^\]]*\])*(?:~[0-9]+)?(\n?)\z`)
	copyNumber   = regexp.MustCompile(`~[0-9]+\n?\z`)
	unprettyName = regexp.MustCompile(`[A-Z-]`)
)

// writtenType is written_type: the type as the file spells it.
func writtenType(node string) string {
	kind, _, _ := strings.Cut(modulePath.ReplaceAllLiteralString(node, ""), ".")
	return kind
}

// typeOf is type_of: the type under the name the drawing rules use.
func typeOf(node string) string {
	written := writtenType(node)
	for short, public := range renamedTypes {
		if written == public {
			return short
		}
	}
	return written
}

// nameOf is name_of: the name without type, keys and copy number.
func nameOf(node string) string {
	_, name, _ := strings.Cut(modulePath.ReplaceAllLiteralString(node, ""), ".")
	return keyOrCopy.ReplaceAllString(name, "$1")
}

// baseOf is base_of: the node without its own keys and copy number.
func baseOf(node string) string { return keysAndCopy.ReplaceAllString(node, "$1") }

func providerOf(node string) (graph.Provider, bool) {
	kind := typeOf(node)
	for _, p := range providerPrefixes {
		if strings.HasPrefix(kind, p.prefix) {
			return p.provider, true
		}
	}
	return "", false
}

// structure is validate: what makes a file no graph at all.
func structure(v graph.Value) []string {
	file, ok := v.(*graph.Dict)
	if !ok || file.Len() == 0 {
		return []string{"Top level must be a non-empty JSON object."}
	}
	var problems []string
	var providers []graph.Provider
	note := func(node string) {
		if p, ok := providerOf(node); ok {
			providers = append(providers, p)
		}
	}
	for node, value := range file.All() {
		note(node)
		quoted := graph.PyRepr(graph.Str(node))
		if !address.MatchString(node) {
			problems = append(problems, fmt.Sprintf("Bad node address: %s (expected '<type>.<name>')", quoted))
		}
		targets, ok := value.(*graph.List)
		if !ok {
			problems = append(problems, quoted+": value must be a list of node addresses")
			continue
		}
		for _, t := range targets.Items {
			s, ok := t.(graph.Str)
			if ok {
				note(string(s))
			}
			if !ok || !address.MatchString(string(s)) {
				problems = append(problems, quoted+": bad target address "+graph.PyRepr(t))
			}
		}
		if len(distinct(targets.Items)) != len(targets.Items) {
			problems = append(problems, quoted+": duplicate targets")
		}
	}
	if msg := graph.MixedProvidersMessage(providers); msg != "" {
		problems = append(problems, msg)
	}
	return problems
}

//go:embed node_types.txt
var nodeTypes string

// checker holds a graph while its warnings are collected.
type checker struct {
	g       *graph.Graph // without hidden types
	nodes   []string     // sorted
	edges   [][2]string  // links that are arrows, not containment
	parents *graph.Graph // node to the boxes that list it
	found   []string
}

func (c *checker) warn(format string, args ...any) {
	c.found = append(c.found, fmt.Sprintf(format, args...))
}

// warnings is warnings: what draws, but not as the author probably meant.
func warnings(file *graph.Graph, more bool) []string {
	c := &checker{g: graph.NewGraph(), parents: graph.NewGraph()}
	// Hidden types are not drawn, nor are their arrows. Peerings are hidden as
	// icons but drawn as lines, so they are still checked.
	hidden := func(node string) bool {
		kind := typeOf(node)
		return hiddenTypes[kind] && groupLinks[kind] == ""
	}
	for node, links := range file.All() {
		if !hidden(node) {
			c.g.SetLinks(node, slices.DeleteFunc(links.Slice(), hidden)...)
		}
	}
	c.nodes = nodesOf(c.g)
	for node, links := range c.g.All() {
		box := containerTypes[typeOf(node)]
		for _, target := range links.All() {
			if box {
				c.parents.SetDefault(target, graph.NewNames()).Append(node)
			} else {
				c.edges = append(c.edges, [2]string{node, target})
			}
		}
	}
	c.unknownTypes(more)
	c.oldNames()
	c.arrowsToContainers()
	c.sharedServiceArrows(more)
	c.peerings()
	c.severalContainers()
	c.unnumberedTargets()
	c.nameStyle()
	if more {
		c.circles()
	}
	return c.found
}

// nodesOf returns every node and target once, sorted.
func nodesOf(g *graph.Graph) []string {
	set := map[string]bool{}
	for node, links := range g.All() {
		set[node] = true
		for _, target := range links.All() {
			set[target] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// ownTypes are drawn with an icon that the reference does not have: those of
// icons.ExtraTypes.
func ownTypes() []string {
	return []string{
		"aws_cloudfront_origin_access_control",
		"azurerm_ai_services", "azurerm_cognitive_account_project", "azurerm_cognitive_deployment", "google_dialogflow_cx_generator",
		"google_dialogflow_cx_playbook", "google_dialogflow_cx_tool", "google_dialogflow_cx_webhook",
		"google_discovery_engine_assistant", "google_discovery_engine_chat_engine",
	}
}

func (c *checker) unknownTypes(more bool) {
	known := strings.Fields(nodeTypes)
	if more {
		known = append(known, ownTypes()...)
	}
	slices.Sort(known)
	unknown := map[string]bool{}
	for _, node := range c.nodes {
		kind := typeOf(node)
		if _, ok := slices.BinarySearch(known, kind); !ok && groupLinks[kind] == "" {
			unknown[kind] = true
		}
	}
	const looked, longest = 25, 100 // a search for similar types takes a while
	for i, kind := range slices.Sorted(maps.Keys(unknown)) {
		provider, ok := providerOf(kind + ".x")
		if !ok {
			continue
		}
		var candidates []string
		for _, t := range known {
			if i >= looked || len(kind) > longest {
				break
			}
			if p, _ := providerOf(t + ".x"); p == provider && renamedTypes[t] == "" {
				candidates = append(candidates, t)
			}
		}
		hint := ""
		if near := suggestions(kind, candidates, 3); len(near) > 0 {
			hint = " Did you mean " + strings.Join(near, " or ") + "?"
		}
		c.warn("Unknown type %s draws a blank icon.%s Use a type from the supported node types list.",
			graph.PyRepr(graph.Str(kind)), hint)
	}
}

func (c *checker) oldNames() {
	old := map[string]bool{}
	for _, node := range c.nodes {
		if kind := writtenType(node); renamedTypes[kind] != "" {
			old[kind] = true
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(old)) {
		c.warn("%s is an old name: use %s, which draws the same.", kind, renamedTypes[kind])
	}
}

func (c *checker) arrowsToContainers() {
	for _, e := range c.edges {
		kind := typeOf(e[1])
		if groupLinks[typeOf(e[0])] == kind {
			continue // a peering pointing at the network it connects to
		}
		if containerTypes[kind] {
			c.warn("Arrow %s -> %s is not drawn: %s is a container. Point at a node inside it.", e[0], e[1], kind)
		}
	}
}

// sharedServiceArrows warns of arrows that are left out at a shared service. We
// draw them if either end is of a type in alwaysDrawLine. The reference does not
// if they come from the shared service (KW-56), and its script says so; that is
// what it finds without more.
func (c *checker) sharedServiceArrows(more bool) {
	arrows := map[string][]string{} // shared service to what it is linked with
	for _, e := range c.edges {
		from, to := typeOf(e[0]), typeOf(e[1])
		switch {
		case permissionSources[from]: // drawn even into a shared service
		case more && (alwaysDrawLine[from] || alwaysDrawLine[to]):
		case sharedServices[from]:
			arrows[e[0]] = append(arrows[e[0]], e[1])
		case sharedServices[to] && !alwaysDrawLine[from] && !containerTypes[to]:
			arrows[e[1]] = append(arrows[e[1]], e[0])
		}
	}
	for _, shared := range slices.Sorted(maps.Keys(arrows)) {
		others := arrows[shared]
		slices.Sort(others)
		provider, _ := providerOf(shared)
		group, hint := sharedGroup[string(provider)], ""
		if group != "" {
			if c.g.Get(group).Contains(shared) {
				continue // grouped on purpose, so hidden arrows are expected
			}
			hint = " List it in " + group + " to draw it in the Shared Services box."
		}
		c.warn("Arrows between %s and %s are not drawn: %s is a shared service.%s",
			shared, strings.Join(others, ", "), typeOf(shared), hint)
	}
}

func (c *checker) peerings() {
	for _, node := range c.nodes {
		network := groupLinks[typeOf(node)]
		if network == "" {
			continue
		}
		other := func(n string) bool { return typeOf(n) != network }
		own := slices.DeleteFunc(c.parents.Get(node).Slice(), other)
		remote := slices.DeleteFunc(c.g.Get(node).Slice(), other)
		loop := slices.ContainsFunc(own, func(n string) bool { return slices.Contains(remote, n) })
		if len(own) == 0 || len(remote) == 0 || loop {
			c.warn("%[1]s is drawn as a line between two %[2]s boxes, so list it in its own %[2]s and "+
				`have it list the other: "%[2]s.a": [..., "%[1]s"], "%[1]s": ["%[2]s.b"]. `+
				"Otherwise it is not drawn.", node, network)
		}
	}
}

func (c *checker) severalContainers() {
	nodes := c.parents.Keys()
	slices.Sort(nodes)
	outside := graph.OuterBoxes(c.parents)
	for _, node := range nodes {
		boxes := c.parents.Get(node).Slice()
		if len(boxes) < 2 {
			continue
		}
		// A box that already holds another of the node's boxes (a resource
		// group around its subnet) is the listing to drop, not the inner one.
		around := outside[node]
		var inner, outer []string
		for _, box := range boxes {
			if around[box] {
				outer = append(outer, box)
			} else {
				inner = append(inner, box)
			}
		}
		in, out := strings.Join(inner, ", "), strings.Join(outer, ", ")
		if in != "" && out != "" {
			what := "them"
			if len(inner) == 1 {
				what = "it"
			}
			c.warn("%[1]s is listed in %[2]s and also in %[3]s, which already contains %[4]s. "+
				"Remove %[1]s from %[3]s and keep it in %[2]s.", node, in, out, what)
		}
		if len(inner) != 1 {
			if in == "" {
				in = strings.Join(boxes, ", ")
			}
			c.warn("%s is listed in %s but is drawn in only one of them; "+
				"use numbered copies (~1, ~2) for one per container.", node, in)
		}
	}
}

// circles warns of boxes that contain each other, directly or through others.
func (c *checker) circles() {
	boxes := slices.DeleteFunc(slices.Clone(c.nodes), func(n string) bool { return !containerTypes[typeOf(n)] })
	groups := graph.Groups(boxes, func(box string) []string { return c.g.Get(box).Slice() })
	groups = slices.DeleteFunc(groups, func(circle []string) bool { return len(circle) < 2 }) // one that lists itself changes nothing
	for _, circle := range groups {
		slices.Sort(circle)
	}
	slices.SortFunc(groups, func(a, b []string) int { return strings.Compare(a[0], b[0]) })
	for _, circle := range groups {
		if len(circle) == 2 {
			c.warn("%[1]s and %[2]s list each other, but only one can be inside the other. "+
				"Keep the listing in the outer one and remove the other.", circle[0], circle[1])
			continue
		}
		c.warn("%s are containers that are inside each other in a circle. "+
			"Keep each only in the one around it.", strings.Join(circle, ", "))
	}
}

func (c *checker) unnumberedTargets() {
	numbered := map[string]bool{}
	for _, node := range c.nodes {
		if copyNumber.MatchString(node) {
			numbered[baseOf(node)] = true
		}
	}
	for _, e := range c.edges {
		if numbered[e[1]] {
			c.warn("%[1]s points at %[2]s, which has numbered copies; point at %[2]s~1, %[2]s~2 ... "+
				"or an extra node can appear.", e[0], e[1])
		}
	}
}

func (c *checker) nameStyle() {
	for _, node := range c.nodes {
		if unprettyName.MatchString(nameOf(node)) {
			c.warn("%s: use a lowercase snake_case name; hyphens and capitals are mangled in the label.", node)
		}
	}
}

// Summary describes the result in a few words, for an error message.
func (r Report) Summary() string {
	if r.OK() {
		return "valid"
	}
	if len(r.Errors) == 1 {
		return "1 error"
	}
	return strconv.Itoa(len(r.Errors)) + " errors"
}
