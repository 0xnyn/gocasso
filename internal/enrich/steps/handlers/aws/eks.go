package awshandlers

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

const (
	eksCluster   = "aws_eks_cluster"
	eksNodeGroup = "aws_eks_node_group"
	eksFargate   = "aws_eks_fargate_profile"
)

func handleEKS(st *enrich.State, env enrich.Env) {
	handleEKSClusterGrouping(st, env)
	expandEKSAutoModeClusters(st, env)
	linkEKSControlPlaneToNodes(st, env)
	matchNodeGroupsToSubnets(st, env)
	matchFargateProfilesToSubnets(st, env)
	linkNodeGroupsToWorkerNodes(st, env)
}

// isEKSAutoMode is is_eks_auto_mode.
//
// Upstream quirk (KW-121): node_pools decides alone if it is set, even when "enabled" is
// false.
func isEKSAutoMode(st *enrich.State, cluster string) bool {
	if st.Corrects(enrich.KW121) && handlers.AutoModeOff(st.NodeMeta(cluster)) {
		st.MarkCorrected(enrich.KW121)
		return false
	}
	config := st.NodeMeta(cluster).Get("compute_config")
	isTuple := false
	if text, ok := config.(graph.Str); ok {
		var err error
		if config, isTuple, err = graph.LiteralEval(string(text)); err != nil {
			return false
		}
	}
	if l, ok := config.(*graph.List); ok && !isTuple {
		if len(l.Items) == 0 {
			return false
		}
		config = l.Items[0]
	}
	d, ok := config.(*graph.Dict)
	if !ok {
		return false
	}
	pools := d.Get("node_pools")
	if !graph.Truthy(pools) {
		return graph.PyEqual(d.Get("enabled"), graph.Bool(true))
	}
	switch pools := pools.(type) {
	case graph.Str:
		return strings.Contains(string(pools), "system")
	case *graph.List:
		return pools.Contains(graph.Str("system"))
	case *graph.Dict:
		return pools.Has("system")
	case *graph.Set:
		return pools.Has(graph.Str("system"))
	default:
		handlers.Raise("node_pools of %s is %s, which has no items", cluster, graph.PyRepr(pools))
		return false
	}
}

// selfManagedNodeGroups is _self_managed_node_groups: the autoscaling groups
// that carry the cluster's tag, or whose launch template the cluster points at.
//
// Upstream quirk (KW-120): the tag is looked for in the text of all attributes, so
// cluster "a" also finds the groups of cluster "ab".
func selfManagedNodeGroups(st *enrich.State, cluster string) []string {
	name := metaText(st, cluster, "name")
	templates := containing(st.OriginalGraph.Get(cluster).Slice(), "aws_launch_template")
	var groups []string
	for _, asg := range keysContaining(st, "aws_autoscaling_group") {
		if st.Corrects(enrich.KW120) {
			tagged := name != "" && tagNames(graph.PyRepr(st.NodeMeta(asg)), "kubernetes.io/cluster/"+name)
			if tagged != (name != "" && strings.Contains(graph.PyRepr(st.NodeMeta(asg)), "kubernetes.io/cluster/"+name)) {
				st.MarkCorrected(enrich.KW120)
			}
			if tagged || slices.ContainsFunc(templates, func(t string) bool {
				return st.OriginalGraph.Get(t).Contains(firstPart(asg, "~"))
			}) {
				groups = append(groups, asg)
			}
			continue
		}
		tagged := name != "" && strings.Contains(graph.PyRepr(st.NodeMeta(asg)), "kubernetes.io/cluster/"+name)
		launched := slices.ContainsFunc(templates, func(t string) bool {
			return st.OriginalGraph.Get(t).Contains(firstPart(asg, "~"))
		})
		if tagged || launched {
			groups = append(groups, asg)
		}
	}
	return sorted(groups)
}

// expandEKSAutoModeClusters replaces a cluster in auto mode by a copy _1, _2...
// in a box of managed instances in each subnet, all behind one service node.
//
// Upstream quirk (KW-121): only the first cluster in auto mode is handled. Whatever else
// points at the cluster gets the copies in reverse order.
//
// The correction of KW-121 handles them all. The boxes and the service of those
// after the first have the name of the cluster in theirs.
func expandEKSAutoModeClusters(st *enrich.State, _ enrich.Env) {
	first := true
	for _, cluster := range keysContaining(st, eksCluster) {
		if !isEKSAutoMode(st, cluster) {
			continue
		}
		if first {
			expandAutoModeCluster(st, cluster, "aws_managed_ec2_", "aws_eks_service.eks")
			first = false
			continue
		}
		if !st.Corrects(enrich.KW121) {
			return
		}
		st.MarkCorrected(enrich.KW121)
		name := lastPart(st, cluster)
		expandAutoModeCluster(st, cluster, "aws_managed_ec2_"+name+"_", "aws_eks_service."+name)
	}
}

func expandAutoModeCluster(st *enrich.State, cluster, boxes, service string) {
	parents := parentsOf(st, cluster)
	subnets := sortedNodes(st, containing(parents, "aws_subnet"))
	if len(subnets) <= 1 {
		return
	}
	var copies []string
	for i, subnet := range subnets {
		numbered := fmt.Sprintf("%s_%d", cluster, i+1)
		copies = append(copies, numbered)
		st.Graph.SetLinks(numbered)
		handlers.SetMeta(st, numbered, handlers.CopyMeta(st, cluster))
		managed := fmt.Sprintf("aws_group.%s%d", boxes, i+1)
		st.Graph.SetLinks(managed, numbered)
		handlers.SetMeta(st, managed, &graph.Dict{})
		links := st.Graph.Get(subnet).Slice()
		for j, link := range links {
			if link == cluster {
				links[j] = managed
			}
		}
		st.Graph.SetLinks(subnet, links...)
	}
	st.Graph.SetLinks(service, copies...)
	handlers.SetMeta(st, service, &graph.Dict{})

	controlPlane := controlPlaneBox(st, cluster)
	for _, parent := range parents {
		links := st.Graph.Get(parent)
		at := links.Index(cluster)
		if parent == controlPlane || at < 0 {
			continue
		}
		links.Remove(cluster)
		for _, c := range copies {
			links.Insert(at, c)
		}
	}
	if st.RemoveLink(controlPlane, cluster) {
		st.Graph.Get(controlPlane).Append(service)
	}
	st.DeleteNode(cluster, true, true)
}

func controlPlaneBox(st *enrich.State, cluster string) string {
	return "aws_account.eks_control_plane_" + lastPart(st, cluster)
}

// handleEKSClusterGrouping puts each cluster in a box for its control plane and
// takes it out of the network if it has workers to show there. If it has none,
// Karpenter is assumed: the cluster gets a copy in each subnet.
//
// Upstream quirk (KW-120): node groups and Fargate profiles count for every cluster,
// whichever they belong to.
func handleEKSClusterGrouping(st *enrich.State, env enrich.Env) {
	clusters := keysContaining(st, eksCluster)
	if len(clusters) == 0 {
		return
	}
	managed := len(keysContaining(st, eksNodeGroup)) > 0 || len(keysContaining(st, eksFargate)) > 0
	for _, cluster := range clusters {
		box := controlPlaneBox(st, cluster)
		if !st.Graph.Has(box) {
			st.Graph.SetLinks(box)
			meta := &graph.Dict{}
			meta.Set("type", graph.Str("eks_service"))
			meta.Set("name", graph.Str("EKS Service - "+lastPart(st, cluster)))
			handlers.SetMeta(st, box, meta)
		}
		st.Graph.Get(box).AppendNew(cluster)
		if isEKSAutoMode(st, cluster) { // expandEKSAutoModeClusters comes next
			continue
		}
		if st.Corrects(enrich.KW120) {
			own := slices.ContainsFunc(slices.Concat(keysContaining(st, eksNodeGroup), keysContaining(st, eksFargate)),
				func(n string) bool { return belongsToCluster(st, n, cluster) })
			if own != managed {
				st.MarkCorrected(enrich.KW120)
			}
			managed = own
		}
		selfManaged := selfManagedNodeGroups(st, cluster)
		if !managed && len(selfManaged) == 0 {
			spreadKarpenterCluster(st, cluster, box)
			continue
		}
		for _, node := range st.Graph.Keys() {
			if slices.Contains(env.Common.Tables.EKSContainerTypes, graph.TypeOf(node)) {
				st.RemoveLink(node, cluster)
			}
		}
		if len(selfManaged) > 0 {
			links := graph.NewNames()
			for _, link := range st.Graph.Get(cluster).All() {
				if !strings.Contains(link, "aws_launch_template") {
					links.Append(link)
				}
			}
			for _, asg := range selfManaged {
				if !st.Graph.Get(cluster).Contains(asg) {
					links.Append(asg)
				}
			}
			st.Graph.Set(cluster, links)
		}
	}
}

// spreadKarpenterCluster gives a cluster in several subnets a copy in each, and
// a Karpenter node too if anything hints at Karpenter.
//
// Upstream quirk (KW-120): the names of the Karpenter nodes do not include the cluster,
// so those of a second cluster replace the first's.
func spreadKarpenterCluster(st *enrich.State, cluster, box string) {
	var subnets []string
	for _, node := range keysContaining(st, "aws_subnet") {
		if st.Graph.Get(node).Contains(cluster) {
			subnets = append(subnets, node)
		}
	}
	st.SortNodes(subnets)
	if len(subnets) <= 1 {
		return
	}
	var copies []string
	for i, subnet := range subnets {
		numbered := fmt.Sprintf("%s~%d", cluster, i+1)
		copies = append(copies, numbered)
		st.Graph.SetLinks(numbered)
		if !st.Meta.Has(cluster) {
			handlers.Raise("%s has no metadata", cluster)
		}
		st.Meta.Set(numbered, handlers.CopyMeta(st, cluster))
		st.RemoveLink(subnet, cluster)
		st.Graph.Get(subnet).Append(numbered)
	}
	st.RemoveLink(box, cluster)
	st.Graph.SetLinks(cluster, copies...)
	st.Graph.Get(box).Append(cluster)

	karpenter := func(resourceType string) []string {
		return slices.DeleteFunc(keysContaining(st, resourceType), func(n string) bool {
			return !strings.Contains(strings.ToLower(n), "karpenter")
		})
	}
	roles, queues := karpenter("aws_iam_role"), karpenter("aws_sqs_queue")
	tagged := slices.ContainsFunc(subnets, func(s string) bool {
		return strings.Contains(metaText(st, s, "tags"), "karpenter.sh/discovery")
	})
	if len(roles) == 0 && len(queues) == 0 && !tagged {
		return
	}
	var nodes []string
	for i, subnet := range subnets {
		node := fmt.Sprintf("tv_karpenter.karpenter~%d", i+1)
		if st.Graph.Has(node) && st.Corrects(enrich.KW120) {
			node = fmt.Sprintf("tv_karpenter.karpenter_%s~%d", lastPart(st, cluster), i+1)
			st.MarkCorrected(enrich.KW120)
		}
		nodes = append(nodes, node)
		st.Graph.SetLinks(node, copies[i])
		meta := &graph.Dict{}
		meta.Set("label", graph.Str("Karpenter"))
		st.Meta.Set(node, meta)
		st.Graph.Get(subnet).Append(node)
	}
	for _, role := range sorted(roles) {
		if len(containing(st.Graph.Get(role).Slice(), "aws_iam_instance_profile")) > 0 {
			st.Graph.Get(role).Append(copies...)
		}
	}
	const eventTarget = "aws_cloudwatch_event_target"
	for _, queue := range sorted(queues) {
		if st.OriginalGraph == nil {
			handlers.Raise("the state has no original_graphdict")
		}
		fed := len(containing(st.OriginalGraph.Get(queue).Slice(), eventTarget)) > 0
		for node, targets := range st.OriginalGraph.All() {
			fed = fed || strings.Contains(node, eventTarget) && targets.Contains(queue)
		}
		if fed {
			st.Graph.Get(queue).Append(nodes...)
		}
	}
}

// linkClustersToNodeGroups links each cluster to the given node groups that name
// it, or whose cluster is not known.
//
// Upstream quirk (KW-120): "names it" means that the cluster's label occurs in the text
// of cluster_name, so cluster "a" gets nearly every node group.
func linkClustersToNodeGroups(st *enrich.State, clusters, nodeGroups []string) {
	for _, cluster := range clusters {
		label, base := firstPart(lastPart(st, cluster), "~"), firstPart(cluster, "~")
		for _, group := range nodeGroups {
			if !st.Meta.Has(group) {
				continue
			}
			ref := metaText(st, group, "cluster_name")
			if st.Corrects(enrich.KW120) {
				if belongsToCluster(st, group, cluster) {
					handlers.Links(st, cluster).AppendNew(group)
				} else if strings.Contains(ref, base) || strings.Contains(ref, label) || ref == "True" || ref == "" || ref == "None" {
					st.MarkCorrected(enrich.KW120)
				}
				continue
			}
			if strings.Contains(ref, base) || strings.Contains(ref, label) || ref == "True" || ref == "" || ref == "None" {
				handlers.Links(st, cluster).AppendNew(group)
			}
		}
	}
}

func linkEKSControlPlaneToNodes(st *enrich.State, _ enrich.Env) {
	linkClustersToNodeGroups(st, keysContaining(st, eksCluster), keysContaining(st, eksNodeGroup))
}

// matchNodeGroupsToSubnets gives a node group in several subnets a copy in each.
// Without subnet_ids it is in every subnet with "private" in its name.
func matchNodeGroupsToSubnets(st *enrich.State, _ enrich.Env) {
	groups := keysContaining(st, eksNodeGroup)
	subnets := sortedNodes(st, keysContaining(st, "aws_subnet"))
	for _, group := range groups {
		if strings.Contains(group, "~") {
			continue
		}
		references := handlers.SubnetReferences(st.NodeMeta(group).Get("subnet_ids"))
		var matching []string
		for _, s := range subnets {
			if len(references) > 0 && handlers.SubnetIDMatches(st, s, references) ||
				len(references) == 0 && strings.Contains(strings.ToLower(s), "private") {
				matching = append(matching, s)
			}
		}
		if len(references) > 0 && st.Corrects(enrich.KW24) {
			matching = handlers.NamedSubnets(st, group, subnets, references, matching)
		}
		if len(matching) == 1 {
			handlers.Links(st, matching[0]).AppendNew(group)
		}
		if len(matching) <= 1 {
			continue
		}
		for i, subnet := range matching {
			numbered := numberedCopyOf(st, group, i+1)
			handlers.Links(st, subnet).AppendNew(numbered)
		}
		for _, s := range subnets {
			st.RemoveLink(s, group)
		}
		st.DeleteNode(group, false, true)
	}
	linkClustersToNodeGroups(st, keysContaining(st, eksCluster), keysContaining(st, eksNodeGroup))
}

// numberedCopyOf returns the name of copy n of a node, making it if there is
// none.
func numberedCopyOf(st *enrich.State, node string, n int) string {
	numbered := fmt.Sprintf("%s~%d", node, n)
	if !st.Graph.Has(numbered) {
		st.Graph.Set(numbered, st.Graph.Get(node).Clone())
		handlers.SetMeta(st, numbered, handlers.CopyMeta(st, node))
	}
	return numbered
}

// linkNodeGroupsToWorkerNodes links node groups to the autoscaling groups and
// instances that are tagged as theirs, and notes the wanted size on those
// without any link.
//
// Upstream quirk (KW-120): an autoscaling group with any node group's tag is linked to
// every node group.
func linkNodeGroupsToWorkerNodes(st *enrich.State, _ enrich.Env) {
	const tag = "eks:nodegroup-name"
	groups := keysContaining(st, eksNodeGroup)
	instances := keysContaining(st, "aws_instance")
	asgs := keysContaining(st, "aws_autoscaling_group")
	for _, group := range groups {
		label := strings.NewReplacer("~", "", "[", "", "]", "").Replace(lastPart(st, group))
		// str(meta.get("tags", {})): without tags the text is "{}"
		tagsOf := func(node string) string {
			if v, ok := st.NodeMeta(node).Lookup("tags"); ok {
				return graph.PyStr(v)
			}
			return "{}"
		}
		for _, asg := range asgs {
			tags := tagsOf(asg)
			if st.Corrects(enrich.KW120) {
				if namesNodeGroup(st, asg, group, label) {
					handlers.Links(st, group).AppendNew(asg)
				} else if st.Meta.Has(asg) && (strings.Contains(lastPart(st, asg), label) ||
					strings.Contains(tags, label) || strings.Contains(tags, tag)) {
					st.MarkCorrected(enrich.KW120)
				}
				continue
			}
			if st.Meta.Has(asg) && (strings.Contains(lastPart(st, asg), label) ||
				strings.Contains(tags, label) || strings.Contains(tags, tag)) {
				handlers.Links(st, group).AppendNew(asg)
			}
		}
		for _, instance := range instances {
			if !strings.Contains(tagsOf(instance), tag) {
				continue
			}
			tags := st.NodeMeta(instance).GetDict("tags")
			if tags == nil {
				handlers.Raise("tags of %s are not a map", instance)
			}
			v, ok := tags.Lookup(tag)
			if ok && strings.Contains(graph.PyStr(v), label) || !ok && label == "" {
				handlers.Links(st, group).AppendNew(instance)
			}
		}
		if meta := st.NodeMeta(group); meta != nil && st.Graph.Get(group).Len() == 0 {
			meta.Set("note", graph.Str("Manages worker nodes (count: "+metaText(st, group, "desired_size")+")"))
		}
	}
}

// matchFargateProfilesToSubnets gives a Fargate profile in several subnets a
// copy in each; whatever pointed at the profile points at all copies.
func matchFargateProfilesToSubnets(st *enrich.State, _ enrich.Env) {
	profiles := keysContaining(st, eksFargate)
	subnets := keysContaining(st, "aws_subnet")
	for _, profile := range profiles {
		if strings.Contains(profile, "~") {
			continue
		}
		references := handlers.SubnetReferences(st.NodeMeta(profile).Get("subnet_ids"))
		var matching []string
		for _, s := range subnets {
			named := slices.ContainsFunc(references, func(ref graph.Value) bool {
				return strings.Contains(graph.PyStr(ref), lastPart(st, s))
			})
			if named || handlers.SubnetIDMatches(st, s, references) {
				matching = append(matching, s)
			}
		}
		if st.Corrects(enrich.KW24) {
			matching = handlers.NamedSubnets(st, profile, subnets, references, matching)
		}
		if len(matching) == 1 {
			handlers.Links(st, matching[0]).AppendNew(profile)
		}
		if len(matching) <= 1 {
			continue
		}
		var copies []string
		for i, subnet := range sortedNodes(st, matching) {
			numbered := numberedCopyOf(st, profile, i+1)
			copies = append(copies, numbered)
			handlers.Links(st, subnet).AppendNew(numbered)
			st.RemoveLink(subnet, profile)
		}
		for _, node := range slices.Concat(keysContaining(st, eksCluster), st.Graph.Keys()) {
			if st.RemoveLink(node, profile) {
				st.Graph.Get(node).AppendNew(copies...)
			}
		}
		st.DeleteNode(profile, false, true)
	}
}

// tagNames reports whether a text has a tag key as a whole, not as the start of
// a longer one.
func tagNames(text, key string) bool {
	for {
		_, rest, found := strings.Cut(text, key)
		if !found {
			return false
		}
		if r, _ := utf8.DecodeRuneInString(rest); r != '-' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return true
		}
		text = rest
	}
}

// belongsToCluster corrects KW-120: whether a node group or Fargate profile is
// of a cluster. add_relations has found the reference to it, or its cluster_name
// is the cluster's name. If neither is known it is, if there is no other
// cluster.
func belongsToCluster(st *enrich.State, group, cluster string) bool {
	of := func(node string) string {
		node = firstPart(node, "~")
		for original := range st.GraphWithRelations.All() {
			// expandEKSAutoModeClusters names its copies cluster_1, cluster_2...
			if n, ok := strings.CutPrefix(node, original+"_"); ok && !st.GraphWithRelations.Has(node) {
				if _, ok := graph.PyInt(n); ok {
					return original
				}
			}
		}
		return node
	}
	group, cluster = of(group), of(cluster)
	if !st.GraphWithRelations.Has(cluster) {
		return false // a service node or the like
	}
	linked := func(c string) bool {
		return slices.Contains(graph.Parents(st.GraphWithRelations, group), c) ||
			slices.ContainsFunc(st.GraphWithRelations.Get(group).Slice(), func(l string) bool { return graph.SameResource(l, c) })
	}
	value := func(node, key string) string {
		v, _ := planFirst(st)(node, key).(graph.Str)
		return strings.Trim(string(v), `"' `)
	}
	named := func(c string) bool { return value(c, "name") != "" && value(c, "name") == value(group, "cluster_name") }
	if linked(cluster) || named(cluster) {
		return true
	}
	for other := range st.GraphWithRelations.All() {
		if other != cluster && graph.TypeOf(other) == eksCluster {
			return false // it is one of several, and not known to be this one
		}
	}
	return true
}

// namesNodeGroup reports whether an autoscaling group is tagged with the name of
// a node group, or has it for its own.
func namesNodeGroup(st *enrich.State, asg, group, label string) bool {
	if firstPart(lastPart(st, asg), "~") == firstPart(lastPart(st, group), "~") {
		return true
	}
	name, _ := planFirst(st)(group, "node_group_name").(graph.Str)
	for _, view := range []*graph.Dict{st.OriginalMeta, st.Meta} {
		v := view.GetDict(firstPart(asg, "~")).GetDict("tags").Get("eks:nodegroup-name")
		if v == nil {
			continue
		}
		text := strings.Trim(graph.PyStr(v), `"' `)
		if text == label || name != "" && text == string(name) || slices.ContainsFunc(graph.References(text),
			func(r graph.Reference) bool { return graph.SameResource(group, r.String()) }) {
			return true
		}
	}
	return false
}
