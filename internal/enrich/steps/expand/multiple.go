package expand

import (
	"context"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// CreateMultipleResources is create_multiple_resources: it replaces every
// resource with a count by numbered copies, "name~1", "name~2"..., and links
// them to the copies of what the original was linked to.
//
// It returns a [NodeLimitError] if the graph would exceed Options.MaxNodes and
// a [CrashError] where the reference stops with a Python exception.
func CreateMultipleResources(ctx context.Context, st *enrich.State, env enrich.Env) error {
	x := &expander{st: st, env: env, homes: map[string][]string{}}
	if err := x.findMultiple(); err != nil {
		return err
	}
	x.linkToAllCopies()
	if err := x.handleCountResources(ctx); err != nil {
		return err
	}
	if err := x.handleSingularReferences(ctx); err != nil {
		return err
	}
	cleanupCrossSubnet(st)
	for _, resource := range x.multiple {
		if err := ctx.Err(); err != nil {
			return err
		}
		x.replaceByCopies(resource)
	}
	x.deleteCopiedSecurityGroups()
	extendSecurityGroups(st)
	return nil
}

// expander is one run of create_multiple_resources.
type expander struct {
	st  *enrich.State
	env enrich.Env
	// multiple is multi_resources: the nodes to copy, in graph order.
	multiple []string
	// homes holds, for each resource, the subnets it was in before any copy was
	// placed, for the correction of KW-20.
	homes map[string][]string
}

// copyName is the name of copy n, counted from 1.
func copyName(resource string, n int) string { return resource + "~" + strconv.Itoa(n) }

// isShared is whether the reference takes a node for a shared service, which is
// not copied. Upstream quirk (KW-113): one in a module is not recognised.
func (x *expander) isShared(resource string) bool {
	shared := x.env.Rules.Tables.SharedServices
	return byType(x.st, slices.Contains(shared, firstType(resource)), slices.Contains(shared, graph.TypeOf(resource)))
}

// findMultiple collects the nodes with an attribute that asks for copies.
//
// Upstream quirk (KW-106): for_each and target_size select a node but do not count in
// _get_instance_count, so such a node becomes a single copy, "~1".
func (x *expander) findMultiple() error {
	for node := range x.st.Graph.All() {
		if isCopy(node) || strings.HasPrefix(node, "tv_") {
			continue
		}
		if x.st.Meta == nil {
			return keyError("meta_data")
		}
		v := x.st.Meta.Get(node)
		if !graph.Truthy(v) {
			continue
		}
		meta, err := asDict(v)
		if err != nil {
			return err
		}
		asks := slices.ContainsFunc(
			[]string{"count", "desired_count", "min_capacity", "max_capacity", "for_each", "target_size"},
			func(attribute string) bool { return graph.Truthy(meta.Get(attribute)) })
		if asks && x.st.Corrects(enrich.KW21) && !scales(node) && !slices.ContainsFunc(
			[]string{"count", "desired_count", "for_each", "target_size"},
			func(attribute string) bool { return graph.Truthy(meta.Get(attribute)) }) {
			x.st.MarkCorrected(enrich.KW21)
			continue // a capacity of something else, such as a table
		}
		if asks && x.st.Corrects(enrich.KW106) && !slices.ContainsFunc(x.env.Common.Tables.CountAttributes,
			func(attribute string) bool { return graph.Truthy(meta.Get(attribute)) }) {
			x.st.MarkCorrected(enrich.KW106)
			continue // each instance is a node already
		}
		if asks && !x.wantsCopies(node, meta) {
			continue
		}
		if asks && x.consolidatedInto(node) == "" {
			x.multiple = append(x.multiple, node)
		}
	}
	return nil
}

// wantsCopies corrects KW-107 and the first half of KW-109. A number that the
// source gives by an expression is the one that the plan has, and is put in its
// place. If nobody knows it, or it is zero, as that of a service that is
// scaled down for now, there is one resource, and it stays as it is.
func (x *expander) wantsCopies(node string, meta *graph.Dict) bool {
	for _, attribute := range []string{"count", "desired_count", "min_capacity", "max_capacity"} {
		v := meta.Get(attribute)
		if !graph.Truthy(v) || strings.HasSuffix(attribute, "_capacity") && !scales(node) {
			continue
		}
		n, known := wholeNumber(v)
		if !known {
			if !x.st.Corrects(enrich.KW107) {
				return true
			}
			x.st.MarkCorrected(enrich.KW107)
			if n, known = x.planned(node, attribute); !known {
				return false
			}
			meta.Set(attribute, n)
		}
		if graph.PyEqual(n, graph.Int(0)) && x.st.Corrects(enrich.KW109) {
			x.st.MarkCorrected(enrich.KW109)
			return false
		}
		return true // what is wanted comes before the limits
	}
	return true
}

// planned returns the number that the plan has for an attribute of a node, or of
// the resources that were merged into it if those agree.
func (x *expander) planned(node, attribute string) (graph.Value, bool) {
	if n, ok := wholeNumber(x.st.OriginalMeta.GetDict(node).Get(attribute)); ok {
		return n, true
	}
	var found graph.Value
	for part, v := range x.st.ConsolidatedInto.All() {
		// A variant has the name of the node it was, and another type.
		into, _ := v.(graph.Str)
		if strings.TrimPrefix(string(into), graph.TypeOf(string(into))) != strings.TrimPrefix(node, graph.TypeOf(node)) {
			continue
		}
		if n, ok := wholeNumber(x.st.OriginalMeta.GetDict(part).Get(attribute)); ok {
			if found != nil && !graph.PyEqual(found, n) {
				return nil, false
			}
			found = n
		}
	}
	return found, found != nil
}

// wholeNumber reads a count that is a number or the text of one.
func wholeNumber(v graph.Value) (graph.Value, bool) {
	switch v := v.(type) {
	case graph.Int, *graph.BigInt:
		return v, true
	case graph.Float:
		return graph.Int(int(v)), float64(v) == math.Trunc(float64(v)) && math.Abs(float64(v)) < math.MaxInt32
	case graph.Str:
		n, err := strconv.Atoi(strings.Trim(string(v), `" `))
		return graph.Int(n), err == nil
	}
	return nil, false
}

// instanceCount is _get_instance_count.
//
// Upstream quirk (KW-21): min_capacity comes before the desired count, and any resource
// with such an attribute is copied, a DynamoDB table too (DEVIATIONS.md, KW-21).
func (x *expander) instanceCount(resource string, meta *graph.Dict) (*big.Int, error) {
	if x.st.Corrects(enrich.KW21) {
		return x.plannedCount(resource, meta)
	}
	for _, attribute := range x.env.Common.Tables.CountAttributes {
		if v := meta.Get(attribute); graph.Truthy(v) {
			return parseCount(v)
		}
	}
	return big.NewInt(1), nil
}

// plannedCount is instanceCount with the correction of KW-21: the number wanted
// comes before the limits, and only a scaling resource has limits.
func (x *expander) plannedCount(resource string, meta *graph.Dict) (*big.Int, error) {
	attributes := []string{"count", "desired_count"}
	if scales(resource) {
		attributes = append(attributes, "min_capacity", "max_capacity")
	}
	count := big.NewInt(1)
	for _, attribute := range attributes {
		if v := meta.Get(attribute); graph.Truthy(v) {
			n, err := parseCount(v)
			if err != nil {
				return nil, err
			}
			count = n
			break
		}
	}
	for _, attribute := range x.env.Common.Tables.CountAttributes {
		if v := meta.Get(attribute); graph.Truthy(v) {
			if n, err := parseCount(v); err != nil || n.Cmp(count) != 0 {
				x.st.MarkCorrected(enrich.KW21)
			}
			break
		}
	}
	return count, nil
}

// scales reports whether min_capacity and max_capacity of a resource are about
// numbers of instances.
func scales(resource string) bool {
	return strings.Contains(graph.TypeOf(resource), "autoscaling")
}

// handleCountResources is handle_count_resources: it adds the copies. The
// originals stay for now.
func (x *expander) handleCountResources(ctx context.Context) error {
	planned := make([]PlannedCopies, 0, len(x.multiple))
	for _, resource := range x.multiple {
		meta, err := itemDict(x.st.Meta, resource)
		if err != nil {
			return err
		}
		count, err := x.instanceCount(resource, meta)
		if err != nil {
			return err
		}
		planned = append(planned, PlannedCopies{Resource: resource, Count: count})
	}
	if err := checkNodeBudget(planned, x.st.Graph.Len(), x.env.Options.MaxNodes); err != nil {
		return err
	}
	for _, p := range planned {
		count := math.MaxInt
		if p.Count.IsInt64() {
			count = int(p.Count.Int64())
		}
		for n := 1; n <= count; n++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := x.addCopy(p.Resource, n); err != nil {
				return err
			}
		}
	}
	return nil
}

// addCopy adds copy n of a resource, and of the resources it is linked to whose
// copy n it now names.
func (x *expander) addCopy(resource string, n int) error {
	links, err := x.addNumberSuffix(n, resource)
	if err != nil || x.isShared(resource) {
		return err
	}
	x.st.Graph.Set(copyName(resource, n), links)
	x.st.Meta.Set(copyName(resource, n), graph.DeepCopy(x.st.Meta.Get(resource)))
	if err := x.addMultiplesToParents(n, resource); err != nil {
		return err
	}
	// The list is the live one: what follows may change it under the loop.
	for _, link := range links.All() {
		if err := x.copyLinked(link, n); err != nil {
			return err
		}
	}
	return nil
}

// linkToAllCopies is the correction of KW-209: a link to a resource that an
// earlier step has replaced by copies goes to all of them. Resources that are
// copied here find the copy with their own number, in addNumberSuffix.
//
// Upstream quirk (KW-209): copyLinked moves such a link to the second copy, and
// the first is left out: of its security group, for example.
func (x *expander) linkToAllCopies() {
	if !x.st.Corrects(enrich.KW209) {
		return
	}
	for node, links := range x.st.Graph.All() {
		if isCopy(node) || slices.Contains(x.multiple, node) {
			continue
		}
		for _, link := range links.Slice() {
			if x.st.Graph.Has(link) || isCopy(link) {
				continue
			}
			copies := copiesOf(x.st, link)
			if len(copies) < 2 || slices.ContainsFunc(copies, links.Contains) {
				continue
			}
			links.Remove(link)
			links.AppendNew(copies...)
			x.st.MarkCorrected(enrich.KW209)
		}
	}
}

// copyLinked makes sure that a copy that something links to exists, with the
// links of its original, or of the copy before it.
func (x *expander) copyLinked(link string, n int) error {
	g, source := x.st.Graph, original(link)
	if !isCopy(link) ||
		len(graph.KeysContaining(&g.Map, source)) == 0 ||
		slices.Contains(x.multiple, source) ||
		x.consolidatedInto(source) != "" ||
		strings.HasPrefix(source, "tv_") {
		return nil
	}
	if n == 1 {
		if !g.Has(source) || g.Has(copyName(source, 1)) {
			return nil
		}
		g.Set(link, g.Get(source).Clone())
		if err := x.addMultiplesToParents(n, source); err != nil {
			return err
		}
		x.st.DeleteNode(source, false, false)
		return nil
	}
	if previous, ok := g.Lookup(copyName(source, n-1)); ok && !g.Has(link) {
		g.Set(link, previous.Clone())
	} else if same := g.Get(copyName(source, n)); same.Len() > 0 {
		g.Set(link, same.Clone())
	}
	return x.addMultiplesToParents(n, source)
}

// addNumberSuffix is add_number_suffix: the links of a resource, with those to a
// resource that has a copy n replaced by that copy.
//
// Upstream quirk (KW-18): a copy belongs to a link if its name *contains* the link's, so
// a link to aws_x.web also brings in aws_x.web_admin~1 and the copies in every
// module. Copies are matched by number, never by the index that the source
// gives (DEVIATIONS.md, KW-18).
func (x *expander) addNumberSuffix(n int, resource string) (*graph.Names, error) {
	g := x.st.Graph
	if len(graph.KeysContaining(&g.Map, resource)) == 0 {
		return graph.NewNames(), nil
	}
	links, ok := g.Lookup(resource)
	if !ok {
		return nil, keyError(resource)
	}
	numbered := links.Clone()
	for _, link := range links.Slice() {
		candidates := graph.KeysContaining(&g.Map, link)
		if x.st.Corrects(enrich.KW10) {
			candidates = x.copiesFor(candidates, link, n)
		}
		for _, candidate := range candidates {
			if !isCopy(candidate) || copySuffix(candidate) != strconv.Itoa(n) || numbered.Contains(candidate) {
				continue
			}
			multiple, err := x.needsMultiple(graph.NoModuleName(candidate), resource)
			if err != nil {
				return nil, err
			}
			if (multiple || g.Has(candidate)) && !links.Contains(candidate) {
				numbered.Append(candidate)
				numbered.Remove(link)
			}
		}
	}
	return numbered, nil
}

// copiesFor returns those of the candidates that are copies of the resource a
// link is to, and not of one with a longer name or in another module.
func (x *expander) copiesFor(candidates []string, link string, n int) []string {
	return slices.DeleteFunc(candidates, func(c string) bool {
		if graph.SameResource(c, link) {
			return false
		}
		if isCopy(c) && copySuffix(c) == strconv.Itoa(n) {
			x.st.MarkCorrected(enrich.KW10)
		}
		return true
	})
}

// addMultiplesToParents is add_multiples_to_parents: the nodes that point at a
// resource and are not copied themselves get a link to its copy n in place of
// the one to the resource. A subnet gets it only if n is its position.
//
// Upstream quirk (KW-20): that position is the one among all subnets of the graph,
// sorted as text, so "~10" comes before "~2" (DEVIATIONS.md, KW-20), and the
// subnets of other networks count too.
//
// Upstream quirk (KW-110): parents are found by prefix, so those of aws_x.web_admin also
// get copies of aws_x.web, which they never named. Several filters depend on
// words in names: "aws_group.shared", "cluster", "aws_route_table.".
func (x *expander) addMultiplesToParents(n int, resource string) error {
	g := x.st.Graph
	var subnets []string
	parents := x.st.Parents(resource, enrich.KW110)
	if _, ok := x.homes[resource]; !ok && (x.st.Corrects(enrich.KW20) || x.st.Corrects(enrich.KW109)) {
		homes := slices.DeleteFunc(slices.Clone(parents), func(p string) bool {
			return graph.TypeOf(p) != "aws_subnet" || isCopy(p)
		})
		x.st.SortNodes(homes)
		x.homes[resource] = homes
	}
	if homes := x.homes[resource]; n > len(homes) && len(homes) > 0 && x.st.Corrects(enrich.KW109) {
		// More copies than subnets are dealt out in turn.
		if home := homes[(n-1)%len(homes)]; g.Has(home) && g.Has(copyName(resource, n)) {
			g.Get(home).AppendNew(copyName(resource, n))
			x.st.MarkCorrected(enrich.KW109)
		}
	}
	for _, parent := range parents {
		if strings.HasPrefix(parent, "tv_") || slices.Contains(x.multiple, parent) {
			continue
		}
		name := copyName(resource, n)
		switch {
		case isCopy(parent):
			name = resource + "~" + copySuffix(parent)
		case byType(x.st, strings.Contains(parent, "aws_subnet"), graph.IsSubnet(parent)):
			if subnets == nil {
				subnets = graph.KeysContaining(&g.Map, "aws_subnet")
				slices.Sort(subnets)
			}
			position := slices.Index(subnets, parent)
			if x.st.Corrects(enrich.KW20) {
				if own := slices.Index(x.homes[resource], parent); own != position {
					position = own
					x.st.MarkCorrected(enrich.KW20)
				}
			}
			if position+1 != n {
				continue
			}
		}
		if !x.st.Meta.Has(original(parent)) {
			continue
		}
		if !g.Has(name) && x.st.Corrects(enrich.KW110) {
			x.st.MarkCorrected(enrich.KW110)
			continue // there is no such copy
		}
		meta, err := itemDict(x.st.Meta, original(parent))
		if err != nil {
			return err
		}
		count := meta.Get("count")
		clusters := strings.Contains(name, "cluster") && strings.Contains(parent, "cluster")
		routeTable := strings.Contains(resource, "aws_route_table.")
		if x.st.Corrects(enrich.KW110) { // the types count, not the names
			byType := strings.Contains(graph.TypeOf(name), "cluster") && strings.Contains(graph.TypeOf(parent), "cluster")
			if table := graph.TypeOf(resource) == "aws_route_table"; byType != clusters || table != routeTable {
				clusters, routeTable = byType, table
				x.st.MarkCorrected(enrich.KW110)
			}
		}
		if (graph.Truthy(count) && !graph.PyEqual(count, graph.Int(1))) ||
			strings.HasPrefix(parent, "aws_group.shared") ||
			g.Get(parent).Contains(name) ||
			clusters || routeTable {
			continue
		}
		g.Get(parent).Append(name)
		x.st.RemoveLink(parent, resource)
	}
	return nil
}

// handleSingularReferences is handle_singular_references: a copy's link to a
// resource goes to the resource's copy of the same number, and a merged node
// that is linked to one copy is linked to the others too.
//
// Upstream quirk (KW-111): "the others" are those numbered up to three more than the copy
// it is linked to, so of ten copies a node linked to the first gets four.
//
// Upstream quirk (KW-112): a "~" in a for_each key is taken for a copy's; without a
// number after it the reference raises ValueError and the run ends. With the
// correction there is none, see [enrich.HideTildes].
func (x *expander) handleSingularReferences(ctx context.Context) error {
	g := x.st.Graph
	for node, links := range g.All() {
		if err := ctx.Err(); err != nil {
			return err
		}
		merged := x.consolidatedInto(node) != "" && !strings.Contains(node, "aws_subnet")
		if merged && x.st.Corrects(enrich.KW111) && x.st.Corrects(enrich.KW197) {
			// Step 5 linked the node to every instance that its references are to,
			// so the others are not meant.
			if slices.ContainsFunc(links.Slice(), func(l string) bool {
				return isCopy(l) && x.hasFurtherCopies(node, l)
			}) {
				x.st.MarkCorrected(enrich.KW111)
			}
			merged = false
		}
		for _, link := range links.Slice() {
			if !isCopy(link) {
				if !isCopy(node) {
					continue
				}
				if name := link + "~" + copySuffix(node); g.Has(name) {
					links.AppendNew(name)
					links.Remove(link)
				}
				continue
			}
			skip := func(pattern string) bool { return strings.Contains(link, pattern) }
			if !merged || slices.ContainsFunc(x.env.Rules.Tables.SkipSingularExpansion, skip) {
				continue
			}
			number, ok := graph.PyInt(copySuffix(link))
			if !ok {
				return &CrashError{
					Exception: "ValueError",
					Detail: "invalid literal for int() with base 10: " +
						graph.PyRepr(graph.Str(copySuffix(link))),
				}
			}
			x.linkCopiesUpTo(links, original(link), number.Add(number, big.NewInt(3)))
		}
	}
	return nil
}

// hasFurtherCopies reports whether the reference would link a merged node to
// more copies because it is linked to one.
func (x *expander) hasFurtherCopies(node, link string) bool {
	if slices.ContainsFunc(x.env.Rules.Tables.SkipSingularExpansion, func(p string) bool { return strings.Contains(link, p) }) {
		return false
	}
	number, ok := graph.PyInt(copySuffix(link))
	if !ok {
		return false
	}
	links := x.st.Graph.Get(node).Clone()
	before := links.Len()
	x.linkCopiesUpTo(links, original(link), number.Add(number, big.NewInt(3)))
	return links.Len() > before
}

// linkCopiesUpTo links to those copies of a resource numbered 1 to last that
// exist, by number. The reference tries every number; going by the nodes gives
// the same without a long loop for a large one.
func (x *expander) linkCopiesUpTo(links *graph.Names, resource string, last *big.Int) {
	var numbers []int
	for _, name := range copiesOf(x.st, resource) {
		n, err := strconv.Atoi(name[len(resource)+1:])
		if err == nil && n >= 1 && copyName(resource, n) == name && big.NewInt(int64(n)).Cmp(last) <= 0 {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	for _, n := range numbers {
		links.AppendNew(copyName(resource, n))
	}
}

// replaceByCopies takes the original of a copied resource out of the graph and
// lets everything that points at it point at its copies: a subnet at the one
// for its position, anything else at all.
//
// Upstream quirk (KW-20, KW-109): copies and subnets are sorted as text (DEVIATIONS.md, KW-20).
// A subnet beyond the number of copies gets all of them. A resource whose count
// is zero has no copies and just disappears.
func (x *expander) replaceByCopies(resource string) {
	g := x.st.Graph
	copies := copiesOf(x.st, resource)
	switch {
	case len(copies) > 0 && g.Has(resource):
		g.SetLinks(resource, copies...)
		x.linkToCopies(resource, copies)
		if !x.isShared(resource) {
			x.st.DeleteNode(resource, false, false)
		}
	case len(graph.KeysContaining(&g.Map, resource)) > 0 && !x.isShared(resource):
		x.st.DeleteNode(resource, false, false)
	}
	if g.Has(resource) {
		return
	}
	for _, parent := range x.st.Parents(resource, enrich.KW110) {
		if !strings.HasPrefix(parent, "aws_group.shared") && !isCopy(parent) {
			x.st.RemoveLink(parent, resource)
		}
	}
}

func (x *expander) linkToCopies(resource string, copies []string) {
	g := x.st.Graph
	var subnets []string
	for node, links := range g.All() {
		if node != resource && isSubnet(x.st, node) && links.Contains(resource) {
			subnets = append(subnets, node)
		}
	}
	x.st.SortNodes(subnets)
	for node, links := range g.All() {
		if node == resource || !links.Remove(resource) {
			continue
		}
		if isSubnet(x.st, node) {
			own := copyName(resource, slices.Index(subnets, node)+1)
			if slices.Contains(copies, own) {
				links.AppendNew(own)
				continue
			}
			if x.st.Corrects(enrich.KW109) {
				x.st.MarkCorrected(enrich.KW109)
				continue // there are more subnets than copies
			}
		}
		links.AppendNew(copies...)
	}
}

// copiesOf returns the copies of a node, sorted as text.
func copiesOf(st *enrich.State, node string) []string {
	var copies []string
	for name := range st.Graph.All() {
		if strings.HasPrefix(name, node+"~") {
			copies = append(copies, name)
		}
	}
	st.SortNodes(copies)
	return copies
}

// isSubnet is the reference's test for a subnet of any provider. Upstream quirk (KW-113):
// "_subnet" may be anywhere, also in the name of something else.
func isSubnet(st *enrich.State, node string) bool {
	return byType(st, strings.Contains(node, "_subnet") && !strings.Contains(node, "association"), graph.IsSubnet(node))
}

// byType returns what the reference reads from a name, or with the correction of
// KW-113 what the type says.
func byType(st *enrich.State, faithful, exact bool) bool {
	if !st.Corrects(enrich.KW113) {
		return faithful
	}
	if faithful != exact {
		st.MarkCorrected(enrich.KW113)
	}
	return exact
}

// deleteCopiedSecurityGroups removes the original of every security group that
// has a copy. Links to it stay.
func (x *expander) deleteCopiedSecurityGroups() {
	for _, node := range x.st.Graph.Keys() {
		if isSecurityGroup(x.st, node) && isCopy(node) {
			x.st.DeleteNode(original(node), false, false)
		}
	}
}
