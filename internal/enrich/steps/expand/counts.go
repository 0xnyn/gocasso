package expand

import (
	"context"
	"fmt"
	"iter"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// DetectAndSetCounts is detect_and_set_counts: it gives resources that name
// several subnets or zones a count, so that [CreateMultipleResources] draws one
// copy in each. What spans what is in Tables.MultiInstancePatterns.
func DetectAndSetCounts(_ context.Context, st *enrich.State, env enrich.Env) error {
	patterns, err := compilePatterns(env.Rules.Tables.MultiInstancePatterns)
	if err != nil || len(patterns) == 0 {
		return err
	}
	found, err := scanResources(st, patterns)
	if err != nil {
		return err
	}
	linkSubnetsToSpanningResources(st.Graph, &found.subnetRefs)
	meta := st.Meta
	if meta == nil { // changes are lost, as with tfdata.get("meta_data", {})
		meta = &graph.Dict{}
	}
	if err := applyCounts(st, &found.expansions, patterns, meta); err != nil {
		return err
	}
	return countByReferences(st, patterns, meta)
}

// countByReferences corrects KW-202: a resource that names its subnets through
// variables, outputs or locals, as one in a module does, is in as many as its
// references lead to (KW-197). Its security groups get the same count.
//
// Upstream quirk (KW-202): only references that are written in the block itself
// count.
func countByReferences(st *enrich.State, patterns []spanPattern, meta *graph.Dict) error {
	if !st.Corrects(enrich.KW202) || !st.Corrects(enrich.KW197) {
		return nil
	}
	merged := func(node string) string {
		if into, ok := st.ConsolidatedInto.GetStr(node); ok && !st.Graph.Has(node) {
			return into
		}
		return node
	}
	for node, refs := range sortedReferences(st) {
		drawn := merged(node)
		if !st.Graph.Has(drawn) || graph.Truthy(meta.GetDict(drawn).Get("count")) || isCopy(drawn) {
			continue
		}
		for i := range patterns {
			p := &patterns[i]
			if !slices.Contains(p.ResourceTypes, graph.TypeOf(node)) {
				continue
			}
			through := func(attributes []string, kind string) bool {
				return slices.ContainsFunc(refs, func(r enrich.TypedReference) bool {
					return slices.Contains(attributes, r.Attribute) && r.Type == kind
				})
			}
			if !through(p.TriggerAttributes, "aws_subnet") {
				continue
			}
			subnets := 0
			for subnet, links := range st.GraphWithRelations.All() {
				if graph.TypeOf(subnet) == "aws_subnet" && links.Contains(node) {
					subnets++
				}
			}
			if subnets < 2 {
				continue
			}
			st.MarkCorrected(enrich.KW202)
			if err := setCount(meta, drawn, subnets); err != nil {
				return err
			}
			if !through(p.AlsoExpandAttributes, "aws_security_group") {
				continue
			}
			for _, group := range st.GraphWithRelations.Get(node).All() {
				if graph.TypeOf(group) == "aws_security_group" && !isCopy(group) && st.Graph.Has(group) {
					if err := setCount(meta, group, subnets); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// sortedReferences visits the references by node, in the order of the graph from
// before the merge.
func sortedReferences(st *enrich.State) iter.Seq2[string, []enrich.TypedReference] {
	return func(yield func(string, []enrich.TypedReference) bool) {
		refs := st.References()
		for node := range st.GraphWithRelations.All() {
			if found := refs[node]; len(found) > 0 && !yield(node, found) {
				return
			}
		}
	}
}

// spanPattern is an entry of MULTI_INSTANCE_PATTERNS, ready to use.
type spanPattern struct {
	model.MultiInstancePattern
	reference *regexp.Regexp
	// loop finds the resource a for expression runs over; nil if the pattern is
	// not one for expressions.
	loop *regexp.Regexp
}

// forIn is _FOR_IN: the start of a for expression.
const forIn = `for\s+\w+(?:\s*,\s*\w+)?\s+in\s+(?:values\()?`

func compilePatterns(table []model.MultiInstancePattern) ([]spanPattern, error) {
	patterns := make([]spanPattern, 0, len(table))
	for _, entry := range table {
		p := spanPattern{MultiInstancePattern: entry}
		var err error
		if p.reference, err = compilePython(entry.ResourcePattern); err != nil {
			return nil, fmt.Errorf("resource pattern of %q: %w", entry.Description, err)
		}
		if name, ok := strings.CutPrefix(entry.ResourcePattern, `\$\{`); ok {
			if p.loop, err = compilePython(forIn + name); err != nil {
				return nil, fmt.Errorf("resource pattern of %q: %w", entry.Description, err)
			}
		}
		patterns = append(patterns, p)
	}
	return patterns, nil
}

// children returns what a list or dict holds, and whether v is one.
func children(v graph.Value) ([]graph.Value, bool) {
	switch v := v.(type) {
	case *graph.List:
		return v.Items, true
	case *graph.Dict:
		items := make([]graph.Value, 0, v.Len())
		for _, item := range v.All() {
			items = append(items, item)
		}
		return items, true
	default:
		return nil, false
	}
}

// references is extract_resource_references: every reference in a value, at any
// depth.
func (p *spanPattern) references(v graph.Value) []string {
	var found []string
	if items, ok := children(v); ok {
		for _, item := range items {
			found = append(found, p.references(item)...)
		}
	} else if s, ok := v.(graph.Str); ok {
		for _, m := range p.reference.FindAllStringSubmatch(string(s), -1) {
			found = append(found, m[1])
		}
	}
	return found
}

// countReferences is _count_references: how many resources a value refers to. A
// splat or a for expression over a counted resource counts as its instances.
//
// Upstream quirk (KW-105): the same resource named twice counts twice, and instances are
// counted over all modules, because references carry no module path.
func (p *spanPattern) countReferences(v graph.Value, g *graph.Graph) int {
	total := 0
	if items, ok := children(v); ok {
		for _, item := range items {
			total += p.countReferences(item, g)
		}
		return total
	}
	s, ok := v.(graph.Str)
	if !ok {
		return 0
	}
	text := string(s)
	for _, m := range p.reference.FindAllStringSubmatchIndex(text, -1) {
		rest := text[m[3]:]
		if g.Len() > 0 && (strings.HasPrefix(rest, "[*]") || strings.HasPrefix(rest, ".*")) {
			total += max(graph.InstanceCount(text[m[2]:m[3]], g), 1)
		} else {
			total++
		}
	}
	if p.loop != nil {
		for _, m := range p.loop.FindAllStringSubmatch(text, -1) {
			total += max(graph.InstanceCount(m[1], g), 1)
		}
	}
	return total
}

// countResources is countReferences with the correction of KW-105: each resource
// counts once, however often it is named, and a splat or a for expression counts
// the instances in the module that it is in.
func (p *spanPattern) countResources(v graph.Value, g *graph.Graph, module string) int {
	all := map[string]bool{} // resources of which every instance is meant
	one := map[string]bool{} // a reference with its index
	p.collect(v, func(name, index string, every bool) {
		if every {
			all[name] = true
		} else {
			one[name+index] = true
		}
	})
	total := 0
	for name := range all {
		total += max(instancesIn(g, module, name), 1)
		for ref := range one {
			if ref == name || strings.HasPrefix(ref, name+"[") {
				delete(one, ref)
			}
		}
	}
	return total + len(one)
}

// collect calls found for each reference in a value, at any depth.
func (p *spanPattern) collect(v graph.Value, found func(name, index string, every bool)) {
	if items, ok := children(v); ok {
		for _, item := range items {
			p.collect(item, found)
		}
		return
	}
	s, ok := v.(graph.Str)
	if !ok {
		return
	}
	text := string(s)
	for _, m := range p.reference.FindAllStringSubmatchIndex(text, -1) {
		rest := text[m[3]:]
		index := ""
		if end := strings.Index(rest, "]"); strings.HasPrefix(rest, "[") && end > 0 {
			index = rest[:end+1]
		}
		found(text[m[2]:m[3]], index, index == "[*]" || strings.HasPrefix(rest, ".*"))
	}
	if p.loop != nil {
		for _, m := range p.loop.FindAllStringSubmatch(text, -1) {
			found(m[1], "", true)
		}
	}
}

// instancesIn returns how many instances a resource has in one instance of a
// module, the most if they differ.
func instancesIn(g *graph.Graph, module, name string) int {
	in, most := map[string]int{}, 0
	for node := range g.All() {
		a, err := graph.ParseAddress(node)
		if err != nil || a.Type+"."+a.Name != name ||
			graph.RemoveBracketsAndNumbers(a.ModulePath()) != graph.RemoveBracketsAndNumbers(module) {
			continue
		}
		in[a.ModulePath()]++
		most = max(most, in[a.ModulePath()])
	}
	return most
}

// expansion is how often to draw a resource, and the resources to draw as often
// with it. The reference keeps those in a set, so in no order; here it is the
// order met.
type expansion struct {
	count      int
	associated *graph.Names
}

// spanning is what scanResources finds, by resource in the order met.
type spanning struct {
	st         *enrich.State
	expansions graph.Map[*expansion]
	// subnetRefs holds the subnets named by resources of a pattern with
	// LinkReferencedInstances.
	subnetRefs graph.Map[*graph.Names]
}

// scanResources is _scan_resources_for_patterns: it looks through the parsed
// source for resources that name more than one subnet or zone.
func scanResources(st *enrich.State, patterns []spanPattern) (*spanning, error) {
	found := &spanning{st: st}
	for _, file := range st.Resources.All() {
		blocks, ok := file.(*graph.List)
		if !ok {
			continue
		}
		for _, item := range blocks.Items {
			block, ok := item.(*graph.Dict)
			if !ok {
				return nil, noAttribute(item, "items")
			}
			if err := found.scanBlock(block, patterns, st.Graph); err != nil {
				return nil, err
			}
		}
	}
	return found, nil
}

func (s *spanning) scanBlock(block *graph.Dict, patterns []spanPattern, g *graph.Graph) error {
	for resourceType, v := range block.All() {
		instances, ok := v.(*graph.Dict)
		if !ok {
			continue
		}
		for i := range patterns {
			p := &patterns[i]
			if !slices.Contains(p.ResourceTypes, resourceType) {
				continue
			}
			for name, v := range instances.All() {
				attributes, err := asDict(v)
				if err != nil {
					return err
				}
				// Inside a module the name is already the full address.
				if !strings.HasPrefix(name, "module.") {
					name = resourceType + "." + name
				}
				s.check(name, attributes, p, g)
			}
		}
	}
	return nil
}

// check is _check_instance_for_multi_refs.
//
// Upstream quirk (KW-105): if several trigger attributes name more than one resource,
// the first gives the count, not the largest.
func (s *spanning) check(resource string, attributes *graph.Dict, p *spanPattern, g *graph.Graph) {
	if s.st.Corrects(enrich.KW05) && firstType(graph.NoModuleName(resource)) == "azurerm_public_ip" {
		// One address, whatever the zones that announce it. Without the correction
		// all addresses are one node, and the count goes nowhere.
		s.st.MarkCorrected(enrich.KW05)
		return
	}
	for _, trigger := range p.TriggerAttributes {
		value := attributes.Get(trigger)
		if !graph.Truthy(value) {
			continue
		}
		count := p.countReferences(value, g)
		if s.st.Corrects(enrich.KW105) {
			if exact := p.countResources(value, g, graph.ModuleAddress(resource)); exact != count {
				count = exact
				s.st.MarkCorrected(enrich.KW105)
			}
		}
		if count <= 1 {
			continue
		}
		if p.LinkReferencedInstances {
			refs := s.subnetRefs.SetDefault(resource, graph.NewNames())
			text := graph.PyStr(value)
			for _, m := range p.reference.FindAllStringSubmatch(text, -1) {
				refs.AppendNew(m[1])
			}
			if p.loop != nil {
				for _, m := range p.loop.FindAllStringSubmatch(text, -1) {
					refs.AppendNew(m[1])
				}
			}
		}
		e := s.expansions.SetDefault(resource, &expansion{count: count, associated: graph.NewNames()})
		if count > e.count && s.st.Corrects(enrich.KW105) {
			e.count = count
			s.st.MarkCorrected(enrich.KW105)
		}
		for _, attribute := range p.AlsoExpandAttributes {
			e.associated.AppendNew(p.references(attributes.Get(attribute))...)
		}
	}
}

// linkSubnetsToSpanningResources is _link_subnets_to_spanning_resources: it
// links each subnet that a resource names through a splat or a for expression
// to that resource, unless one of the subnet's instances has the link already.
func linkSubnetsToSpanningResources(g *graph.Graph, subnetRefs *graph.Map[*graph.Names]) {
	for resource, refs := range subnetRefs.All() {
		for _, node := range g.Keys() {
			if isCopy(node) || (node != resource && graph.NoModuleName(node) != resource) {
				continue
			}
			module := strings.TrimSuffix(node, graph.NoModuleName(node))
			for _, ref := range refs.All() {
				linkInstances(g, node, module, ref)
			}
		}
	}
}

func linkInstances(g *graph.Graph, node, module, ref string) {
	var instances []*graph.Names
	for n, links := range g.All() {
		if strings.HasPrefix(n, module+ref+"[") && strings.HasPrefix(graph.NoModuleName(n), ref+"[") && !isCopy(n) {
			instances = append(instances, links)
		}
	}
	if slices.ContainsFunc(instances, func(links *graph.Names) bool { return links.Contains(node) }) {
		return
	}
	for _, links := range instances {
		links.Append(node)
	}
}

// applyCounts is _apply_counts_to_graph: it sets the count of every node a
// found resource stands for, and of its associated resources, unless they have
// one.
func applyCounts(st *enrich.State, found *graph.Map[*expansion], patterns []spanPattern, meta *graph.Dict) error {
	for resource, e := range found.All() {
		for _, node := range matchingNodes(st, resource, patterns) {
			if err := setCount(meta, node, e.count); err != nil {
				return err
			}
		}
		for _, associated := range e.associated.All() {
			if err := setAssociatedCount(st, meta, associated, e.count); err != nil {
				return err
			}
		}
	}
	return nil
}

// matchingNodes is find_matching_node_in_graphdict: the nodes with the
// resource's own name, in any module, or else every node of its type or of a
// type in the same pattern.
//
// Upstream quirk (KW-22): the fallback makes one spanning resource number all others of
// its kind (DEVIATIONS.md, KW-22). The type of a resource in a module reads as
// "module", so if it is no longer a node, every node in any module gets its
// count.
//
// The correction of KW-22 only takes the first, or the node that the resource
// was merged into: its count says nothing about others.
func matchingNodes(st *enrich.State, resource string, patterns []spanPattern) []string {
	g := st.Graph
	var exact, similar []string
	resourceType := firstType(resource)
	types := []string{resourceType}
	for i := range patterns {
		if slices.Contains(patterns[i].ResourceTypes, resourceType) {
			types = patterns[i].ResourceTypes
			break
		}
	}
	for node := range g.All() {
		if isCopy(node) {
			continue
		}
		if node == resource || graph.NoModuleName(node) == resource {
			exact = append(exact, node)
		}
		if t := firstType(node); t == resourceType || slices.Contains(types, t) {
			similar = append(similar, node)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	if st.Corrects(enrich.KW22) {
		var merged []string
		for from, into := range st.ConsolidatedInto.All() {
			node, _ := into.(graph.Str)
			if graph.NoModuleNoNumberName(from) == resource && g.Has(string(node)) && !slices.Contains(merged, string(node)) {
				merged = append(merged, string(node))
			}
		}
		if !slices.Equal(merged, similar) {
			st.MarkCorrected(enrich.KW22)
		}
		return merged
	}
	return similar
}

// setAssociatedCount is _find_associated_node.
//
// Upstream quirk (KW-22): types and names match as soon as one contains the other, so
// the count of aws_security_group.web also goes to aws_security_group.web_db
// and to the rules of both. In a module the "type" is "module" and the "name"
// the module's, so nodes there are not found (DEVIATIONS.md, KW-22).
func setAssociatedCount(st *enrich.State, meta *graph.Dict, resource string, count int) error {
	parts := strings.Split(resource, ".")
	if len(parts) < 2 || parts[1] == "" {
		return nil
	}
	for node := range st.Graph.All() {
		if isCopy(node) {
			continue
		}
		nodeType, rest, _ := strings.Cut(node, ".")
		nodeName, _, _ := strings.Cut(rest, ".")
		same := eitherContains(nodeType, parts[0]) && eitherContains(nodeName, parts[1])
		if st.Corrects(enrich.KW22) {
			exact := graph.NoModuleNoNumberName(node) == parts[0]+"."+parts[1]
			if exact != same {
				st.MarkCorrected(enrich.KW22)
			}
			same = exact
		}
		if !same {
			continue
		}
		if err := setCount(meta, node, count); err != nil {
			return err
		}
	}
	return nil
}

func eitherContains(a, b string) bool { return strings.Contains(a, b) || strings.Contains(b, a) }

// setCount sets the count of a node that has none, or a false one.
func setCount(meta *graph.Dict, node string, count int) error {
	if !meta.Has(node) {
		meta.Set(node, &graph.Dict{})
	}
	attributes, err := itemDict(meta, node)
	if err != nil {
		return err
	}
	if !graph.Truthy(attributes.Get("count")) {
		attributes.Set("count", graph.Int(count))
	}
	return nil
}
