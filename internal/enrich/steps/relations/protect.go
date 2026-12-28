package relations

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

const securityGroupType = "aws_security_group"

// ProtectPlaced is the correction of KW-210; without it, or without the typed
// references of KW-197, it does nothing. Resources that only step 16 puts in
// their subnets, by ids of the plan, get the boxes of their security groups
// there, inside each other if there are several, as KW-199 has it.
//
// Upstream quirk (KW-210): a security group that is in nothing at step 10 is
// removed, before those resources have their place, so what a module protects is
// drawn as if it had no security group.
func ProtectPlaced(ctx context.Context, st *enrich.State, env enrich.Env) error {
	if !st.Corrects(enrich.KW210) || !st.Corrects(enrich.KW197) {
		return nil
	}
	s := &scanner{State: st, env: env}
	for _, node := range st.OriginalGraph.Keys() {
		if graph.TypeOf(node) == securityGroupType {
			s.nodes = append(s.nodes, node)
		}
	}
	if len(s.nodes) == 0 {
		return nil
	}
	type protected struct {
		box     string // the subnet or network, or ""
		groups  []string
		members []string
	}
	var found []*protected
	origins := newOrigins(st)
	// What is in no box is looked at too, as a load balancer whose subnets nobody
	// knows.
	held := map[string]bool{}
	for box, links := range st.Graph.All() {
		if isBox(env, box) {
			for _, node := range links.All() {
				held[node] = true
			}
		}
	}
	loose := slices.DeleteFunc(st.Graph.Keys(), func(n string) bool { return held[n] })
	for _, box := range append(st.Graph.Keys(), "") {
		if err := ctx.Err(); err != nil {
			return err
		}
		content := loose
		if box == "" && !st.Corrects(enrich.KW05) {
			continue // a node that stands for all of its kind is in no box
		}
		if box != "" {
			if kind := graph.TypeOf(box); kind != "aws_subnet" && kind != "aws_vpc" {
				continue
			}
			content = st.Graph.Get(box).Slice()
		}
		for _, node := range content {
			kind := graph.TypeOf(node)
			if isBox(env, node) || kind == "aws_security_group_rule" || strings.HasPrefix(kind, "aws_vpc_security_group_") || origins.inSecurityGroup(node) ||
				graph.TypeOf(box) == "aws_vpc" && origins.inSubnet(node) {
				continue
			}
			groups := origins.securityGroups(s, node)
			if len(groups) == 0 {
				continue
			}
			i := slices.IndexFunc(found, func(p *protected) bool { return p.box == box && slices.Equal(p.groups, groups) })
			if i < 0 {
				i = len(found)
				found = append(found, &protected{box: box, groups: groups})
			}
			found[i].members = append(found[i].members, node)
		}
	}

	uses := map[string]int{}
	for _, p := range found {
		for _, group := range p.groups {
			uses[group]++
		}
	}
	taken := map[string]bool{}
	for group := range uses {
		taken[group] = st.Graph.Has(group) || len(st.NodesLike(group+"~")) > 0
	}
	number := map[string]int{}
	for _, p := range found {
		at := p.box
		for _, group := range p.groups {
			name := group
			if taken[group] { // the group has members that were placed before
				a, _ := graph.ParseAddress(beforeCopy(p.members[0]))
				name += "_" + a.Name
			}
			if uses[group] > 1 {
				number[group]++
				name += "~" + strconv.Itoa(number[group])
			}
			if !st.Graph.Has(name) {
				st.Graph.SetLinks(name)
				if meta := st.OriginalMeta.GetDict(group); meta != nil && !st.Meta.Has(name) {
					st.Meta.Set(name, meta.DeepCopy())
				}
			}
			if at != "" {
				st.Graph.Get(at).AppendNew(name)
			}
			at = name
		}
		for _, member := range p.members {
			st.RemoveLink(p.box, member)
			st.Graph.Get(at).AppendNew(member)
		}
		st.MarkCorrected(enrich.KW210)
	}
	return nil
}

func (o *origins) inType(node, kind string) bool {
	return slices.ContainsFunc(graph.Parents(o.st.Graph, node), func(p string) bool { return graph.TypeOf(p) == kind })
}

func (o *origins) inSecurityGroup(node string) bool { return o.inType(node, securityGroupType) }

func (o *origins) inSubnet(node string) bool { return o.inType(node, "aws_subnet") }

// securityGroups returns the groups that the resources behind a node name, in
// the order of their names.
func (o *origins) securityGroups(s *scanner, node string) []string {
	var groups []string
	for _, resource := range o.of(node) {
		for _, ref := range o.st.References()[resource] {
			if ref.Data || ref.Type != securityGroupType || ref.Attribute == "depends_on" {
				continue
			}
			for _, group := range s.referred(resource, ref) {
				if !slices.Contains(groups, group) {
					groups = append(groups, group)
				}
			}
		}
	}
	slices.Sort(groups)
	return groups
}
