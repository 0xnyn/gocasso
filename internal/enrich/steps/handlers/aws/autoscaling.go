package awshandlers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// handleAutoscaling is aws_handle_autoscaling: it copies the count of the subnet
// a scaled service sits in to the scaling target and to the service.
//
// Upstream quirk (KW-117): the services are those of the first scaling target in the
// graph, whichever target is being looked at.
func handleAutoscaling(st *enrich.State, _ enrich.Env) {
	var targets, subnets []string
	for node := range st.Graph.All() {
		if hasType(node, "aws_appautoscaling_target") {
			targets = append(targets, node)
		}
		if hasType(node, "aws_subnet") {
			subnets = append(subnets, node)
		}
	}
	if len(targets) == 0 {
		return
	}
	if st.Corrects(enrich.KW05) {
		// A scaling target is a box around its service. The cluster that it names
		// too is a node of its own then, with other services perhaps.
		for _, target := range targets {
			for _, link := range st.Graph.Get(target).Slice() {
				if graph.TypeOf(link) == "aws_ecs_cluster" {
					st.RemoveLink(target, link)
				}
			}
		}
	}
	services := st.Graph.Get(keysContaining(st, "aws_appautoscaling_target")[0])
	for _, target := range targets {
		if st.Corrects(enrich.KW117) {
			own := st.Graph.Get(target)
			if !slices.Equal(own.Slice(), services.Slice()) {
				st.MarkCorrected(enrich.KW117)
			}
			services = own
		}
		if graph.Truthy(st.NodeMeta(target).Get("count")) {
			continue
		}
		for _, service := range services.All() {
			i := slices.IndexFunc(subnets, func(s string) bool { return st.Graph.Get(s).Contains(service) })
			if i < 0 {
				continue
			}
			count := st.NodeMeta(subnets[i]).Get("count")
			if count == nil {
				continue
			}
			switch count.(type) {
			case graph.Bool, graph.Int, *graph.BigInt, graph.Str:
				count = toInt(count)
			}
			setCount(st, target, count)
			if !strings.Contains(strings.ToLower(service), "policy") {
				setCount(st, service, count)
			}
		}
	}
}

func setCount(st *enrich.State, node string, count graph.Value) {
	if !st.Meta.Has(node) {
		handlers.SetMeta(st, node, &graph.Dict{})
	}
	st.NodeMeta(node).Set("count", count)
}

// subnetsNamedBy is _subnets_named_by: the subnets whose address occurs in the
// references, sorted, or none if no reference names a subnet.
//
// Upstream quirk (KW-11): a name is only read up to a hyphen (KW-11), and modules are
// ignored, so subnets of that name in every module count.
func subnetsNamedBy(subnets []string, references []graph.Value) []string {
	named := map[string]bool{}
	for _, ref := range references {
		for _, address := range graph.ExtractTerraformResource(graph.PyStr(ref)) {
			parts := strings.Split(address, ".")
			if strings.HasPrefix(parts[len(parts)-2], "aws_subnet") {
				named[graph.NoModuleName(address)] = true
			}
		}
	}
	var found []string
	for _, s := range subnets {
		if named[graph.NoModuleName(graph.RemoveBracketsAndNumbers(firstPart(s, "~")))] {
			found = append(found, s)
		}
	}
	return sorted(found)
}

// expandAutoscalingGroupsToSubnets replaces a group in several subnets by one
// copy for each, with its own copies of its launch templates and policies.
//
// Upstream quirk (KW-118): every ECS cluster in the graph is deleted along with a group,
// whether it has to do with it or not.
//
// Upstream quirk (KW-118): a node that points at another launch template whose name
// starts like this one's gets links to this one's copies.
func expandAutoscalingGroupsToSubnets(st *enrich.State, _ enrich.Env) {
	groups := keysContaining(st, "aws_autoscaling_group")
	subnets := sortedNodes(st, keysContaining(st, "aws_subnet"))
	for _, asg := range groups {
		if strings.Contains(asg, "~") {
			continue
		}
		zones := st.NodeMeta(asg).Get("vpc_zone_identifier")
		references := handlers.SubnetReferences(zones)
		matching := subnetsNamedBy(subnets, references)
		if len(matching) == 0 {
			for _, s := range subnets {
				if handlers.SubnetIDMatches(st, s, references) {
					matching = append(matching, s)
				}
			}
		}
		if st.Corrects(enrich.KW24) {
			matching = handlers.NamedSubnets(st, asg, subnets, references, matching)
		}
		if len(matching) <= 1 {
			continue
		}
		expandAutoscalingGroup(st, asg, matching, subnets)
	}
}

func expandAutoscalingGroup(st *enrich.State, asg string, matching, subnets []string) {
	children := st.Graph.Get(asg).Slice()
	templates := containing(children, "aws_launch_template")
	policies := containing(children, "aws_autoscaling_policy")
	clusters := keysContaining(st, "aws_ecs_cluster")
	if st.Corrects(enrich.KW118) && len(clusters) > 0 {
		clusters = nil // they are no part of the group
		st.MarkCorrected(enrich.KW118)
	}

	for i, subnet := range matching {
		numbered := func(node string) string { return fmt.Sprintf("%s~%d", node, i+1) }
		st.Graph.SetLinks(numbered(asg))
		handlers.SetMeta(st, numbered(asg), handlers.CopyMeta(st, asg))
		for _, part := range slices.Concat(templates, policies) {
			st.Graph.Set(numbered(part), st.Graph.Get(part).Clone())
			handlers.SetMeta(st, numbered(part), handlers.CopyMeta(st, part))
			st.Graph.Get(numbered(asg)).Append(numbered(part))
		}
		handlers.Links(st, subnet).Append(numbered(asg))
	}
	for _, subnet := range subnets {
		st.RemoveLink(subnet, asg)
	}
	st.DeleteNode(asg, false, true)

	for _, template := range templates {
		for _, parent := range parentsOf(st, template) {
			if parent == asg || strings.HasPrefix(parent, asg+"~") {
				continue
			}
			st.RemoveLink(parent, template)
			for i := range matching {
				handlers.Links(st, parent).AppendNew(fmt.Sprintf("%s~%d", template, i+1))
			}
		}
		st.DeleteNode(template, false, false)
	}
	for _, node := range slices.Concat(policies, clusters) {
		st.DeleteNode(node, false, false)
	}
}
