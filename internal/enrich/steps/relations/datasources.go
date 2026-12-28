package relations

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/icons"
)

// errNoGraph stands for the KeyError Python raises for a missing key.
var errNoGraph = errors.New("the state has no graph, node list or metadata")

func checkState(st *enrich.State) error {
	if st.Graph == nil || st.Meta == nil || st.NodeList == nil {
		return errNoGraph
	}
	return nil
}

// lookupOnlyTypes is EXCLUDED_DATA_SOURCE_TYPES: data sources that only look
// something up and are nothing to draw.
func lookupOnlyTypes() []string {
	return []string{
		"aws_availability_zones",
		"aws_region",
		"aws_caller_identity",
		"aws_partition",
		"aws_ami",
		"aws_arn",
		"aws_ip_ranges",
		"aws_prefix_list",
		"aws_canonical_user_id",
		"aws_billing_service_account",
		"aws_elb_service_account",
		"aws_iam_policy_document",
		"aws_iam_policy",
		"aws_kms_key",
		"aws_kms_alias",
		"aws_ssm_parameter",
		"aws_secretsmanager_secret",
		"aws_secretsmanager_secret_version",
		"azurerm_client_config",
		"azurerm_role_definition",
		"azurerm_platform_image",
		"azurerm_shared_image_version",
		"google_project",
		"google_client_config",
		"google_client_openid_userinfo",
		"google_compute_zones",
		"google_compute_image",
		"google_container_engine_versions",
		"google_iam_policy",
	}
}

// scopeTypes is _SKIP_DS_TYPES: a reference to one of these data sources only
// names a scope, so it makes no link.
func scopeTypes() []string {
	return []string{
		"aws_vpc",
		"azurerm_virtual_network",
		"google_compute_network",
		"azurerm_subscription",
		"azurerm_resource_group",
		"google_project",
	}
}

// InjectDataSourceNodes is inject_data_source_nodes: data sources that a
// resource refers to become nodes, with the attributes the plan's prior state
// has for them, and are linked to their users, VPC and subnets.
func InjectDataSourceNodes(_ context.Context, st *enrich.State, env enrich.Env) error {
	prior := st.Plan.GetDict("prior_state")
	if prior.Len() == 0 {
		return nil
	}
	sources := &graph.Dict{}
	collectDataSources(prior.GetDict("values").GetDict("root_module"), sources)
	if sources.Len() == 0 {
		return nil
	}
	referenced := findReferencedDataSources(st, sources)
	if st.Corrects(enrich.KW16) {
		// Two nodes cannot have one name, and the links of the data source are not
		// those of the resource.
		referenced = slices.DeleteFunc(referenced, func(node string) bool {
			if !st.Graph.Has(node) {
				return false
			}
			st.MarkCorrected(enrich.KW16)
			env.Warnf("inject_data_source_nodes", "data.%s is not drawn: a resource has the same type and name", node)
			return true
		})
	}
	if len(referenced) == 0 {
		return nil
	}
	if err := checkState(st); err != nil {
		return err
	}
	injected := false
	for _, node := range referenced {
		if st.Graph.Has(node) {
			continue
		}
		st.Graph.SetLinks(node)
		st.NodeList.Append(node)
		meta := sources.GetDict(node)
		meta.Set("module", graph.Str("main"))
		meta.Set("_data_source", graph.Bool(true))
		st.Meta.Set(node, meta)
		injected = true
	}
	if err := createDataSourceEdges(st, referenced); err != nil {
		return err
	}
	linkDataReferences(st, env, referenced)
	synthesizeVPC(st)
	AddVPCImpliedRelations(st)
	if injected {
		placeDataSourcesInSubnets(st, referenced)
	}
	return nil
}

// collectDataSources is _collect_data_sources: it adds the attributes of every
// data source in a module of the prior state, and its child modules, to result.
//
// Upstream quirk (KW-16): the name loses its "data.", so a data source and a managed
// resource of the same type and name are taken for one (KW-16).
func collectDataSources(module, result *graph.Dict) {
	excluded := lookupOnlyTypes()
	for _, item := range items(module.GetList("resources")) {
		resource, _ := item.(*graph.Dict)
		if mode, _ := resource.GetStr("mode"); mode != "data" {
			continue
		}
		if kind, _ := resource.GetStr("type"); slices.Contains(excluded, kind) {
			continue
		}
		address, _ := resource.GetStr("address")
		var node string
		if strings.Contains(address, ".data.") {
			node = strings.Replace(address, ".data.", ".", 1)
		} else if name, ok := strings.CutPrefix(address, "data."); ok {
			node = name
		} else {
			continue
		}
		if values := resource.GetDict("values"); values.Len() > 0 {
			result.Set(node, values.DeepCopy())
		}
	}
	for _, item := range items(module.GetList("child_modules")) {
		child, _ := item.(*graph.Dict)
		collectDataSources(child, result)
	}
}

func items(l *graph.List) []graph.Value {
	if l == nil {
		return nil
	}
	return l.Items
}

// findReferencedDataSources is _find_referenced_data_sources: the data sources
// whose name follows "data." anywhere in the text of the parsed source.
//
// Upstream quirk (KW-15): this is a substring search. A reference to
// data.aws_lb.main2 also finds aws_lb.main; data sources in modules are never
// found, because the name searched for starts with "data.module."; instances are
// found only where the source spells out the index.
//
// The correction of KW-15 reads whole names. A module's data source counts as
// referenced if its type and name are, in any file: which module a file is of is
// not looked at. Of those that the reference does not find, only types with an
// icon count: others, such as aws_rds_engine_version, look something up and are
// nothing that is deployed.
func findReferencedDataSources(st *enrich.State, sources *graph.Dict) []string {
	text := graph.PyStr(st.Resources)
	named := map[string]bool{}
	for _, m := range dataSourceName.FindAllStringSubmatch(text, -1) {
		named[m[1]] = true
	}
	return slices.DeleteFunc(sources.Keys(), func(node string) bool {
		found := strings.Contains(text, "data."+node)
		if st.Corrects(enrich.KW15) {
			exact := named[graph.WithoutOwnIndex(graph.NoModuleName(node))] && (found || hasIcon(node))
			if exact != found {
				st.MarkCorrected(enrich.KW15)
			}
			found = exact
		}
		return !found
	})
}

func hasIcon(node string) bool {
	table, err := icons.For(string(graph.ProviderForResource(node)))
	if err != nil {
		return false
	}
	_, ok := table.IconPath(graph.TypeOf(node))
	return ok
}

// dataSourceName is type and name in a reference to a data source.
var dataSourceName = regexp.MustCompile(`(?:^|[^\w.-])data\.([A-Za-z_][\w-]*\.[A-Za-z_][\w-]*)`)

// createDataSourceEdges is _create_data_source_edges: it adds the dependencies
// from terraform graph that have a data source at one end, which had no node
// when the base graph was built. They point from dependency to dependent.
//
// Upstream quirk (KW-10, KW-89): the other end is found by prefix, so aws_instance.web also
// links aws_instance.web_admin (KW-10), resources in modules only match if the
// graph has their full name, and an edge to an unknown graph object, whose name
// is empty, links every node.
func createDataSourceEdges(st *enrich.State, sources []string) error {
	objects, edges := items(st.TFGraph.GetList("objects")), items(st.TFGraph.GetList("edges"))
	if len(objects) == 0 || len(edges) == 0 {
		return nil
	}
	names := map[string]string{}
	for _, item := range objects {
		object, _ := item.(*graph.Dict)
		id, ok := object.Lookup("_gvid")
		if !ok {
			return errors.New("an object of the terraform graph has no _gvid")
		}
		name, ok := object.Lookup("name")
		if !ok {
			if name, ok = object.Lookup("label"); !ok {
				name = graph.Str("")
			}
		}
		names[graph.PyRepr(id)] = graph.PyStr(name)
	}
	scopes := scopeTypes()
	// source returns the data source with a name in the terraform graph, or "".
	source := func(name string) string {
		node, ok := strings.CutPrefix(name, "data.")
		if !ok || !slices.Contains(sources, node) {
			return ""
		}
		return node
	}
	// matches reports whether a node is the resource with a name in the terraform
	// graph, which knows no instances.
	matches := func(node, name string) bool {
		faithful := strings.HasPrefix(node, name)
		switch {
		case name == "" && st.Corrects(enrich.KW89):
			st.MarkCorrected(enrich.KW89)
			return false
		case name != "" && st.Corrects(enrich.KW10):
			exact := graph.InstanceBase(node) == name
			if exact != faithful {
				st.MarkCorrected(enrich.KW10)
			}
			return exact
		}
		return faithful
	}
	isScope := func(node string) bool {
		kind, _, _ := strings.Cut(node, ".")
		return slices.Contains(scopes, kind)
	}
	for _, item := range edges {
		edge, _ := item.(*graph.Dict)
		headID, okHead := edge.Lookup("head")
		tailID, okTail := edge.Lookup("tail")
		if !okHead || !okTail {
			return errors.New("an edge of the terraform graph lacks an end")
		}
		head, tail := names[graph.PyRepr(headID)], names[graph.PyRepr(tailID)]
		headSource, tailSource := source(head), source(tail)
		if isScope(headSource) || isScope(tailSource) {
			continue
		}
		if headSource != "" {
			for _, node := range st.Graph.Keys() {
				if matches(node, tail) {
					st.Graph.SetDefault(headSource, graph.NewNames()).AppendNew(node)
				}
			}
		}
		if tailSource != "" {
			for _, node := range st.Graph.Keys() {
				if matches(node, head) {
					st.Graph.Get(node).AppendNew(tailSource)
				}
			}
		}
	}
	return nil
}

// synthesizeVPC is _synthesize_vpc_from_data_sources: if the graph has no VPC,
// it adds one for each vpc_id among the subnets that are data sources.
//
// Upstream quirk (KW-90): the range of the new VPC is a guess, the first subnet's
// address with a prefix eight bits shorter, but at most /16; other subnets of
// the VPC may lie outside. No range is given if any subnet's cannot be read.
func synthesizeVPC(st *enrich.State) {
	if len(nodesOfType(st.Graph, "aws_vpc.")) > 0 {
		return
	}
	var subnets graph.Graph // by VPC
	for node := range st.Meta.All() {
		meta := st.NodeMeta(node)
		id, _ := meta.GetStr("vpc_id")
		if graph.Truthy(meta.Get("_data_source")) && id != "" && strings.HasPrefix(node, "aws_subnet.") {
			subnets.SetDefault(id, graph.NewNames()).Append(node)
		}
	}
	for id, members := range subnets.All() {
		vpc := "aws_vpc." + id
		if st.Graph.Has(vpc) {
			continue
		}
		meta := &graph.Dict{}
		meta.Set("module", graph.Str("main"))
		meta.Set("_data_source", graph.Bool(true))
		meta.Set("_synthetic", graph.Bool(true))
		meta.Set("id", graph.Str(id))
		if cidr, ok := guessVPCRange(st, members); ok {
			if st.Corrects(enrich.KW90) {
				st.MarkCorrected(enrich.KW90)
			} else {
				meta.Set("cidr_block", graph.Str(cidr))
			}
		}
		st.Graph.SetLinks(vpc)
		st.NodeList.Append(vpc)
		st.Meta.Set(vpc, meta)
	}
}

func guessVPCRange(st *enrich.State, subnets *graph.Names) (string, bool) {
	var networks []network
	for _, subnet := range subnets.All() {
		cidr := st.NodeMeta(subnet).Get("cidr_block")
		if !graph.Truthy(cidr) {
			continue
		}
		n, ok := ipNetwork(cidr)
		if !ok {
			return "", false
		}
		networks = append(networks, n)
	}
	if len(networks) == 0 {
		return "", false
	}
	first := networks[0]
	vpc, ok := parseNetwork(fmt.Sprintf("%s/%d", first.addr, min(first.bits-8, 16)))
	return vpc.String(), ok
}

// placeDataSourcesInSubnets is _place_data_sources_in_subnets: a data source
// whose subnet_id or subnets names the id of a subnet is linked from it.
//
// Upstream quirk (KW-91): only the first subnet found counts, so a load balancer in
// three subnets is placed in one.
func placeDataSourcesInSubnets(st *enrich.State, sources []string) {
	byID := map[string]string{}
	for _, node := range nodesOfType(st.Graph, "aws_subnet.") {
		if id, _ := st.NodeMeta(node).GetStr("id"); id != "" {
			byID[id] = node // the last one wins
		}
	}
	for _, node := range sources {
		if !st.Graph.Has(node) || strings.HasPrefix(graph.NoModuleName(node), "aws_subnet.") {
			continue
		}
		meta := st.NodeMeta(node)
		ids := append([]graph.Value{meta.Get("subnet_id")}, items(meta.GetList("subnets"))...)
		placed := false
		for _, id := range ids {
			s, _ := id.(graph.Str)
			subnet, ok := byID[string(s)]
			if !ok {
				continue
			}
			if placed {
				if !st.Corrects(enrich.KW91) {
					break
				}
				st.MarkCorrected(enrich.KW91)
			}
			st.Graph.Get(subnet).AppendNew(node)
			placed = true
		}
	}
}
