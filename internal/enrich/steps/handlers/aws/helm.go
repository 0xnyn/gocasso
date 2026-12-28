package awshandlers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// handleHelmReleases is helm_release_handler: a Karpenter release becomes a node
// in each private subnet; any other release points at the first cluster.
func handleHelmReleases(st *enrich.State, _ enrich.Env) {
	releases := keysContaining(st, "helm_release")
	clusters := keysContaining(st, eksCluster)
	if len(clusters) == 0 {
		return
	}
	for _, release := range releases {
		chart, ok := st.NodeMeta(release).GetStr("chart")
		if !ok && st.NodeMeta(release).Has("chart") {
			handlers.Raise("chart of %s is not a text", release)
		}
		if strings.ToLower(chart) == "karpenter" {
			handleKarpenterRelease(st, release)
		} else {
			handlers.Links(st, release).AppendNew(clusters[0])
		}
	}
}

// handleKarpenterRelease is _handle_karpenter_release.
//
// Upstream quirk (KW-122): only the first node group in the graph gets copies; the other
// unnumbered ones are deleted. Without a private subnet or a node group the
// release is only renamed.
func handleKarpenterRelease(st *enrich.State, release string) {
	name := strings.ReplaceAll(release, "helm_release", "tv_karpenter")
	st.RenameNode(release, name, false, true)

	groups := keysContaining(st, "eks_node_group")
	subnets := sortedNodes(st, slices.DeleteFunc(keysContaining(st, "aws_subnet"), func(s string) bool {
		return !strings.Contains(strings.ToLower(s), "private")
	}))
	clusters := keysContaining(st, eksCluster)
	templates := keysContaining(st, "aws_launch_template")
	if len(subnets) == 0 || len(groups) == 0 {
		return
	}
	if st.Corrects(enrich.KW122) {
		spreadKarpenter(st, name, groups, subnets)
		return
	}
	group := firstPart(groups[0], "~")
	for i, subnet := range subnets {
		numberedGroup, numbered := fmt.Sprintf("%s~%d", group, i+1), fmt.Sprintf("%s~%d", name, i+1)
		st.Graph.SetLinks(numbered, numberedGroup)
		handlers.SetMeta(st, numbered, handlers.CopyMeta(st, name))
		if !st.Graph.Has(numberedGroup) {
			st.Graph.SetLinks(numberedGroup)
			handlers.SetMeta(st, numberedGroup, handlers.CopyMeta(st, groups[0]))
		}
		st.Graph.Get(subnet).Append(numberedGroup, numbered)
		for _, cluster := range clusters {
			st.Graph.Get(cluster).AppendNew(numberedGroup)
		}
		if len(templates) > 0 {
			template := firstPart(templates[0], "~")
			if !st.Graph.Has(template) {
				st.Graph.SetLinks(template)
			}
			st.Graph.Get(template).AppendNew(numberedGroup)
		}
	}

	unnumbered := slices.DeleteFunc(slices.Clone(groups), func(g string) bool { return strings.Contains(g, "~") })
	for _, cluster := range clusters {
		for _, g := range unnumbered {
			st.RemoveLink(cluster, g)
		}
	}
	idle := slices.DeleteFunc(templates, func(t string) bool { return st.Graph.Get(t).Len() > 0 })
	for _, node := range slices.Concat([]string{name}, unnumbered, idle) {
		st.DeleteNode(node, false, true)
	}
}

// spreadKarpenter corrects KW-122: every node group without copies gets one in
// each private subnet, and Karpenter with them. Groups that have copies already
// stay where those are.
func spreadKarpenter(st *enrich.State, name string, groups, subnets []string) {
	numbered := func(node string, i int) string { return fmt.Sprintf("%s~%d", node, i+1) }
	var unnumbered []string
	for _, g := range groups {
		if a, err := graph.ParseAddress(g); err == nil && a.Copy == 0 {
			unnumbered = append(unnumbered, g)
		}
	}
	faithful := firstPart(groups[0], "~")
	if len(unnumbered) > 1 || len(unnumbered) == 1 && unnumbered[0] != faithful || len(unnumbered) == 0 {
		st.MarkCorrected(enrich.KW122)
	}
	for i, subnet := range subnets {
		karpenter := numbered(name, i)
		st.Graph.SetLinks(karpenter, st.Graph.Get(name).Slice()...)
		handlers.SetMeta(st, karpenter, handlers.CopyMeta(st, name))
		for _, held := range st.Graph.Get(subnet).Slice() {
			if graph.TypeOf(held) == "aws_eks_node_group" && !slices.Contains(unnumbered, held) {
				st.Graph.Get(karpenter).AppendNew(held)
			}
		}
		st.Graph.Get(subnet).AppendNew(karpenter)
		for _, g := range unnumbered {
			own := numbered(g, i)
			st.Graph.SetLinks(own, st.Graph.Get(g).Slice()...)
			handlers.SetMeta(st, own, handlers.CopyMeta(st, g))
			st.Graph.Get(karpenter).AppendNew(own)
			st.RemoveLink(subnet, g)
			st.Graph.Get(subnet).AppendNew(own)
		}
	}
	for _, g := range unnumbered {
		for _, links := range st.Graph.All() {
			if links.Remove(g) {
				for i := range subnets {
					links.AppendNew(numbered(g, i))
				}
			}
		}
		st.DeleteNode(g, false, true)
	}
	st.DeleteNode(name, true, true)
}
