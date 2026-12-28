package awshandlers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// The original reads attributes from two places: the plan (original_metadata)
// and the source (meta_data). The ways it combines them differ.

// planFirst returns the plan's value, or the source's if that is unset.
func planFirst(st *enrich.State) func(node, key string) graph.Value {
	return func(node, key string) graph.Value {
		if v := st.OriginalMeta.GetDict(node).Get(key); !handlers.IsUnset(v) {
			return v
		}
		return st.NodeMeta(node).Get(key)
	}
}

// merged returns a value of {**plan, **source}: the source's if it has the key
// at all, even if unset.
func merged(st *enrich.State, node, key string) graph.Value {
	if v, ok := st.NodeMeta(node).Lookup(key); ok {
		return v
	}
	return st.OriginalMeta.GetDict(node).Get(key)
}

// knownValue returns the first value that is set and known: from the plan, then
// from the source, each time for the node or else for the node it is a copy of.
//
// Upstream quirk (KW-129): a real true, and the number 1, read as "known after apply".
func knownValue(st *enrich.State, node, key string) graph.Value {
	for _, source := range []*graph.Dict{st.OriginalMeta, st.Meta} {
		meta := source.GetDict(node)
		if meta.Len() == 0 {
			meta = source.GetDict(firstPart(node, "~"))
		}
		v := meta.Get(key)
		if !handlers.IsUnset(v) && !graph.PyEqual(v, graph.Bool(true)) {
			return v
		}
		if graph.PyEqual(v, graph.Bool(true)) && st.Corrects(enrich.KW129) && !isUnknown(st, node, key) {
			st.MarkCorrected(enrich.KW129)
			return v
		}
	}
	return nil
}

// isUnknown reports whether the plan says that an attribute of a node is only
// known after apply. The marker for that in the metadata is true, which can be a
// real value too. A variant is looked up under the types it can have been.
func isUnknown(st *enrich.State, node, key string) bool {
	if st.PlannedResources == nil {
		return true // nothing to tell them apart by
	}
	drawn, err := graph.ParseAddress(firstPart(node, "~"))
	if err != nil {
		return true
	}
	for _, item := range st.PlannedResources.Items {
		change, _ := item.(*graph.Dict)
		address, _ := change.GetStr("address")
		a, err := graph.ParseAddress(address)
		if err != nil || a.Name != drawn.Name || a.Key.String() != drawn.Key.String() || a.ModulePath() != drawn.ModulePath() ||
			a.Type != drawn.Type && !isVariantOf(st, drawn.Type, a.Type) {
			continue
		}
		_, set := change.GetDict("change").GetDict("after").Lookup(key)
		// The base graph writes the marker into "after" itself, so that does not
		// count as set if the plan calls the attribute unknown.
		return graph.Truthy(change.GetDict("change").GetDict("after_unknown").Get(key)) || !set
	}
	return true
}

func isVariantOf(st *enrich.State, drawn, original string) bool {
	provider, err := rules.Lookup(st.Provider())
	if err != nil {
		return false
	}
	for _, v := range provider.Tables.NodeVariants {
		for _, c := range v.Choices {
			if c.Type == drawn && v.Type == original {
				return true
			}
		}
	}
	return false
}

// metadataNodes is set(meta_data) | set(original_metadata). The original's order
// changes with Python's hash seed; here it is that of the metadata.
func metadataNodes(st *enrich.State) []string {
	nodes := st.Meta.Keys()
	for node := range st.OriginalMeta.All() {
		if !st.Meta.Has(node) {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

// copyNode makes a copy of a node with the given links, and of its metadata in
// both views.
func copyNode(st *enrich.State, node, name string, links []string) {
	st.Graph.SetLinks(name, links...)
	handlers.SetMeta(st, name, handlers.CopyMeta(st, node))
	if v, ok := st.OriginalMeta.Lookup(node); ok {
		st.OriginalMeta.Set(name, graph.DeepCopy(v))
	}
}

// subnetIDs is _collect_subnet_ids_from_meta: the subnet ids in a resource's
// attributes.
//
// Upstream quirk (KW-130): subnet_id may be any text, such as an expression; the ids in
// lists must start with "subnet-".
func subnetIDs(env enrich.Env, meta *graph.Dict) []string {
	var ids []string
	anyID := env.Options.Corrections.Has(enrich.KW130) // whatever it looks like
	fromList := func(v graph.Value) {
		if l, ok := v.(*graph.List); ok {
			for _, item := range l.Items {
				if s, ok := item.(graph.Str); ok && (anyID && s != "" || strings.HasPrefix(string(s), "subnet-")) {
					ids = append(ids, string(s))
				}
			}
		}
	}
	eachBlock := func(key string, visit func(*graph.Dict)) {
		if l := meta.GetList(key); l != nil {
			for _, item := range l.Items {
				if d, ok := item.(*graph.Dict); ok {
					visit(d)
				}
			}
		}
	}
	if id, _ := meta.GetStr("subnet_id"); id != "" {
		ids = append(ids, id)
	}
	for _, key := range env.Common.Tables.SubnetIDAttributes {
		fromList(meta.Get(key))
	}
	eachBlock("network_configuration", func(d *graph.Dict) { fromList(d.Get("subnets")) })
	eachBlock("subnet_mapping", func(d *graph.Dict) { fromList(graph.NewList(d.Get("subnet_id"))) })
	return ids
}

// placer holds the lookups of place_resources_in_subnets.
type placer struct {
	st  *enrich.State
	env enrich.Env
	// subnetByID finds a subnet by its id.
	subnetByID map[string]string
	// groupSubnets gives the subnet ids of a DB subnet group by its name.
	groupSubnets map[string][]string
	// originalType gives the type that a variant such as aws_fargate was.
	originalType map[string]string
}

// placeResourcesInSubnets puts resources in the subnets whose ids their
// attributes hold. Copies are dealt out over the subnets in turn. A load
// balancer in several subnets gets a copy in each.
//
// Upstream quirk (KW-20): copies are sorted as text, so copy 10 comes before copy 2
// (KW-20).
//
// Upstream quirk (KW-130): a subnet_mapping is never looked at, since the attributes are
// first reduced to a list without it.
func placeResourcesInSubnets(st *enrich.State, env enrich.Env) {
	p := &placer{
		st: st, env: env,
		subnetByID: map[string]string{}, groupSubnets: map[string][]string{}, originalType: map[string]string{},
	}
	leaving := st.Leaving()
	for node := range st.Graph.All() {
		if hasType(node, "aws_subnet.") && !leaving[node] {
			if id, _ := p.meta(node).GetStr("id"); id != "" {
				p.subnetByID[id] = node
			}
		}
	}
	if len(p.subnetByID) == 0 {
		return
	}
	for _, node := range metadataNodes(st) {
		if !strings.Contains(graph.NoModuleName(node), "aws_db_subnet_group") {
			continue
		}
		meta := p.meta(node)
		name, ok := meta.GetStr("name")
		ids, isList := meta.Get("subnet_ids").(*graph.List)
		if !ok || !isList && meta.Has("subnet_ids") {
			continue
		}
		p.groupSubnets[name] = nil
		if isList {
			for _, id := range ids.Items {
				if s, ok := id.(graph.Str); ok {
					p.groupSubnets[name] = append(p.groupSubnets[name], string(s))
				}
			}
		}
	}
	for _, v := range env.Rules.Tables.NodeVariants {
		for _, c := range v.Choices {
			p.originalType[c.Type] = v.Type
		}
	}

	instances := &graph.Map[[]string]{}
	for node := range st.Graph.All() {
		if hasType(node, "aws_subnet.") || hasType(node, "aws_vpc.") ||
			hasAnyType(node, env.Common.Tables.PlacementSkippedPrefixes) {
			continue
		}
		base := firstPart(node, "~")
		instances.Set(base, append(instances.Get(base), node))
	}
	for base, copies := range instances.All() {
		p.place(base, copies)
	}
	p.linkVPCsToZones()
}

// meta returns the few attributes that placement reads, from the plan or else
// from the source, without those that are unset.
func (p *placer) meta(node string) *graph.Dict {
	value := planFirst(p.st)
	found := &graph.Dict{}
	for _, key := range p.env.Common.Tables.PlacementAttributes {
		if v := value(node, key); !handlers.IsUnset(v) {
			found.Set(key, v)
		}
	}
	if v := value(node, "subnet_mapping"); !handlers.IsUnset(v) && p.st.Corrects(enrich.KW130) {
		found.Set("subnet_mapping", v)
	}
	return found
}

// subnetIDs returns the ids of subnets in a resource's attributes. With the
// correction of KW-130 an id is one if a subnet has it, whatever it looks like,
// and an expression is none.
func (p *placer) subnetIDs(meta *graph.Dict) []string {
	ids := subnetIDs(p.env, meta)
	if p.st.Corrects(enrich.KW130) {
		ids = slices.DeleteFunc(ids, func(id string) bool { return p.subnetByID[id] == "" })
	}
	return ids
}

func (p *placer) namesSubnets(meta *graph.Dict) bool {
	return len(p.subnetIDs(meta)) > 0 || graph.Truthy(meta.Get("db_subnet_group_name"))
}

// metaOrBorrowed is _meta_with_fallback: a node's attributes, or if they name no
// subnet, and the node is unknown or a variant, those of the first resource of
// its type, or of the type it was, that do.
//
// Upstream quirk (KW-130): that resource may be another one altogether.
func (p *placer) metaOrBorrowed(base string, copies []string) *graph.Dict {
	direct := p.meta(base)
	if direct.Len() == 0 {
		direct = p.meta(copies[0])
	}
	if p.namesSubnets(direct) {
		return direct
	}
	nodeType := graph.TypeOf(base)
	original, isVariant := p.originalType[nodeType]
	if !isVariant {
		for _, node := range append([]string{base}, copies...) {
			if p.st.Meta.Has(node) || p.st.OriginalMeta.Has(node) {
				return direct
			}
		}
	}
	for _, node := range metadataNodes(p.st) {
		if t := graph.TypeOf(node); t == nodeType || isVariant && t == original {
			if meta := p.meta(node); p.namesSubnets(meta) {
				if p.st.Corrects(enrich.KW130) && !p.partOf(node, base) {
					p.st.MarkCorrected(enrich.KW130)
					continue
				}
				return meta
			}
		}
	}
	return direct
}

// partOf reports whether a drawn node stands for a resource: as a variant of it,
// or of the node that it was merged into.
func (p *placer) partOf(resource, drawn string) bool {
	name := func(node string) string {
		a, err := graph.ParseAddress(firstPart(node, "~"))
		if err != nil {
			return node
		}
		return a.ModulePath() + " " + a.Name + a.Key.String()
	}
	into, _ := p.st.ConsolidatedInto.GetStr(resource)
	return name(resource) == name(drawn) || into != "" && name(into) == name(drawn)
}

func (p *placer) place(base string, copies []string) {
	st := p.st
	meta := p.metaOrBorrowed(base, copies)
	ids := p.subnetIDs(meta)
	if len(ids) == 0 {
		group, _ := meta.GetStr("db_subnet_group_name")
		ids = p.groupSubnets[group]
	}
	var subnets []string
	for _, id := range ids {
		if s := p.subnetByID[id]; s != "" && !slices.Contains(subnets, s) {
			subnets = append(subnets, s)
		}
	}
	if len(subnets) == 0 {
		return
	}
	if st.Corrects(enrich.KW130) {
		faithful := p.env
		faithful.Options.Corrections = faithful.Options.Corrections.Without(enrich.KW130)
		before := meta.DeepCopy()
		before.Delete("subnet_mapping")
		if !slices.Equal(subnetIDs(faithful, before), p.subnetIDs(meta)) {
			st.MarkCorrected(enrich.KW130)
		}
	}
	nodeType := graph.TypeOf(base)
	if slices.Contains(p.env.Common.Tables.PlacementLoadBalancers, nodeType) {
		// The aws_lb node beside its variant stands for the service and stays
		// outside
		if nodeType == "aws_lb" && p.hasVariant(base) {
			return
		}
		if len(copies) == 1 && len(subnets) > 1 {
			p.expandLoadBalancer(copies[0], subnets)
			return
		}
	}
	copies = slices.Clone(copies)
	st.SortNodes(copies)
	for i, node := range copies {
		st.Graph.Get(subnets[i%len(subnets)]).AppendNew(node)
	}
}

// hasVariant reports whether there is a node of the variant types with the name
// of a load balancer. Upstream quirk (KW-130): a longer name counts too.
func (p *placer) hasVariant(lb string) bool {
	name := graph.NoModuleName(lb)
	name = name[strings.Index(name, ".")+1:]
	for node := range p.st.Graph.All() {
		if hasAnyType(node, []string{"aws_alb." + name, "aws_nlb." + name, "aws_gwlb." + name}) {
			return true
		}
	}
	return false
}

func (p *placer) expandLoadBalancer(lb string, subnets []string) {
	st := p.st
	links := st.Graph.Get(lb).Slice()
	var copies []string
	for i, subnet := range subnets {
		numbered := fmt.Sprintf("%s~%d", lb, i+1)
		copies = append(copies, numbered)
		if !st.Graph.Has(numbered) {
			copyNode(st, lb, numbered, links)
		}
		st.Graph.Get(subnet).AppendNew(numbered)
	}
	for parent, links := range st.Graph.All() {
		if !slices.Contains(subnets, parent) && links.Remove(lb) {
			links.AppendNew(copies...)
		}
	}
	st.DeleteNode(lb, false, false)
}

// linkVPCsToZones is _link_vpcs_to_az_nodes: a VPC holds the zone boxes of the
// subnets that have its id.
func (p *placer) linkVPCsToZones() {
	vpcByID := map[string]string{}
	for node := range p.st.Graph.All() {
		if hasType(node, "aws_vpc.") {
			if id, _ := p.meta(node).GetStr("id"); id != "" {
				vpcByID[id] = node
			}
		}
	}
	if len(vpcByID) == 0 {
		return
	}
	for zone, subnets := range p.st.Graph.All() {
		if !hasType(zone, "aws_az.") {
			continue
		}
		for _, subnet := range subnets.All() {
			if !hasType(subnet, "aws_subnet.") {
				continue
			}
			id, _ := asKey(p.meta(subnet).Get("vpc_id"))
			vpc := vpcByID[id]
			if vpc != "" && !p.st.Graph.Get(vpc).Contains(zone) {
				p.st.Graph.Get(vpc).Append(zone)
				break
			}
		}
	}
}

// placeGatewayEndpoints takes gateway endpoints out of subnets and puts those in
// no VPC in the one that their vpc_id names.
func placeGatewayEndpoints(st *enrich.State, _ enrich.Env) {
	var vpcs []string
	vpcByID := map[string]string{}
	for node := range st.Graph.All() {
		if hasType(node, "aws_vpc.") {
			vpcs = append(vpcs, node)
			if v := knownValue(st, node, "id"); graph.Truthy(v) {
				if id, ok := asKey(v); ok {
					vpcByID[id] = node
				}
			}
		}
	}
	for node := range st.Graph.All() {
		if !hasType(node, "aws_vpc_endpoint.") || knownValue(st, node, "vpc_endpoint_type") != graph.Str("Gateway") {
			continue
		}
		for parent, links := range st.Graph.All() {
			if hasType(parent, "aws_subnet.") {
				links.Remove(node)
			}
		}
		if slices.ContainsFunc(vpcs, func(v string) bool { return st.Graph.Get(v).Contains(node) }) {
			continue
		}
		if id, ok := asKey(knownValue(st, node, "vpc_id")); ok && vpcByID[id] != "" {
			st.Graph.Get(vpcByID[id]).Append(node)
		}
	}
}
