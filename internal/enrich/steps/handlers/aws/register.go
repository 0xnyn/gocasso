package awshandlers

import (
	"context"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

const provider = "aws"

// change is a ported function: it changes the state in place, and where the
// original would raise it uses [handlers.Raise].
type change func(st *enrich.State, env enrich.Env)

func (c change) step() enrich.Step {
	return func(_ context.Context, st *enrich.State, env enrich.Env) error {
		c(st, env)
		return nil
	}
}

// Register adds the AWS functions to a registry. Besides those that handler
// entries name today, these are all that they could name upstream: every public
// function that takes the state and returns it.
func Register(reg handlers.Registry) {
	reg.RegisterSteps(provider, change(handleSpecialCases).step(), change(matchResources).step())
	reg.RegisterGenerator(provider, "generate_az_node_name", generateAZNodeName)
	for _, f := range []struct {
		name string
		run  change
	}{
		{"handle_special_cases", handleSpecialCases},
		{"aws_handle_autoscaling", handleAutoscaling},
		{"aws_handle_efs", handleEFS},
		{"handle_indirect_sg_rules", handleIndirectSGRules},
		{"handle_sg_relationships", handleSGRelationships},
		{"duplicate_sg_connections", duplicateSGConnections},
		{"aws_handle_sg", handleSG},
		{"aws_handle_lb", handleLB},
		{"aws_handle_agentcore_labels", handleAgentCoreLabels},
		{"aws_handle_agentcore_gateway_targets", handleAgentCoreGatewayTargets},
		{"expand_autoscaling_groups_to_subnets", expandAutoscalingGroupsToSubnets},
		{"aws_handle_eks", handleEKS},
		{"expand_eks_auto_mode_clusters", expandEKSAutoModeClusters},
		{"handle_eks_cluster_grouping", handleEKSClusterGrouping},
		{"link_eks_control_plane_to_nodes", linkEKSControlPlaneToNodes},
		{"match_node_groups_to_subnets", matchNodeGroupsToSubnets},
		{"link_node_groups_to_worker_nodes", linkNodeGroupsToWorkerNodes},
		{"match_fargate_profiles_to_subnets", matchFargateProfilesToSubnets},
		{"helm_release_handler", handleHelmReleases},
		{"match_resources", matchResources},
		{"place_databases", placeDatabases},
		{"place_gateway_endpoints", placeGatewayEndpoints},
		{"place_resources_in_subnets", placeResourcesInSubnets},
		{"aws_handle_vpc_region_grouping", handleVPCRegionGrouping},
		{"aws_handle_s3_cross_region_grouping", handleS3CrossRegionGrouping},
	} {
		reg.Register(provider, f.name, f.run.step())
	}
}

// The idioms below occur all over the original.

// keysContaining is list_of_dictkeys_containing(tfdata["graphdict"], text).
func keysContaining(st *enrich.State, text string) []string {
	return st.NodesLike(text)
}

// parentsOf is list_of_parents(tfdata["graphdict"], node).
func parentsOf(st *enrich.State, node string) []string {
	return st.Parents(node, enrich.KW10)
}

// hasType is get_no_module_name(node).startswith(prefix).
func hasType(node, prefix string) bool { return strings.HasPrefix(graph.NoModuleName(node), prefix) }

// hasAnyType is get_no_module_name(node).startswith(tuple(prefixes)).
func hasAnyType(node string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return hasType(node, p) })
}

// firstPart is node.split(sep)[0].
func firstPart(node, sep string) string {
	first, _, _ := strings.Cut(node, sep)
	return first
}

// lastPart is node.split(".")[-1]. Upstream quirk (KW-19): a dot inside a for_each key
// separates too, so the result can be the tail of a key (KW-19).
func lastPart(st *enrich.State, node string) string {
	faithful := node[strings.LastIndex(node, ".")+1:]
	if !st.Corrects(enrich.KW19) {
		return faithful
	}
	parts := graph.AddressParts(node)
	last := parts[len(parts)-1]
	if last != faithful {
		st.MarkCorrected(enrich.KW19)
	}
	return last
}

// sorted is sorted(names) on a copy.
func sorted(names []string) []string {
	names = slices.Clone(names)
	slices.Sort(names)
	return names
}

// sortedNodes is sorted, or with the correction of KW-20 in the order of the
// numbers in the names.
func sortedNodes(st *enrich.State, names []string) []string {
	names = slices.Clone(names)
	st.SortNodes(names)
	return names
}

func containing(names []string, text string) []string {
	return graph.FindAllResourcesContaining(names, text)
}

// metaText is str(tfdata["meta_data"].get(node, {}).get(key, "")).
func metaText(st *enrich.State, node, key string) string {
	v, ok := st.NodeMeta(node).Lookup(key)
	if !ok {
		return ""
	}
	return graph.PyStr(v)
}

// asKey is a value used as a dict key or looked up in a set: its text and true if
// it is one, "" and false for anything else that Python can hash, which the
// original then does not find. The rest raises.
func asKey(v graph.Value) (string, bool) {
	switch v := v.(type) {
	case graph.Str:
		return string(v), true
	case *graph.List, *graph.Dict, *graph.Set:
		handlers.Raise("%s cannot be looked up", graph.PyRepr(v))
	}
	return "", false
}

// toInt is int(value).
func toInt(v graph.Value) graph.Value {
	n, ok := pyInt(v)
	if !ok {
		handlers.Raise("%s is not a whole number", graph.PyRepr(v))
	}
	return n
}
