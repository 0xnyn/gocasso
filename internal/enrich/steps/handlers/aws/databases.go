package awshandlers

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

var (
	subnetReference      = regexp.MustCompile(`aws_subnet\.[\p{L}\p{N}_-]+`)
	subnetGroupReference = regexp.MustCompile(`aws_db_subnet_group\.[\p{L}\p{N}_-]+`)
)

// subnetGroups holds the lookups of place_databases.
type subnetGroups struct {
	st         *enrich.State
	subnets    []string
	subnetByID map[string]string
	groups     []string
	byName     map[string]string
}

// baseName is the node without module and copy number; an index stays.
func baseName(node string) string { return firstPart(graph.NoModuleName(node), "~") }

// placeDatabases is place_databases: a database that spans zones gets a copy in
// each subnet of its DB subnet group; any other goes in the VPC around the first.
//
// Upstream quirk (KW-129): a multi_az that is only known after apply reads as true.
func placeDatabases(st *enrich.State, env enrich.Env) {
	g := findSubnetGroups(st)
	for _, db := range st.Graph.Keys() {
		name := baseName(db)
		hasPrefix := func(prefix string) bool { return strings.HasPrefix(name, prefix) }
		if strings.Contains(db, "~") || !slices.ContainsFunc(env.Common.Tables.DatabasePrefixes, hasPrefix) ||
			hasPrefix("aws_rds_cluster_parameter") {
			continue
		}
		group := g.groupOf(db)
		if group == "" {
			continue
		}
		// Upstream quirk (KW-205): a subnet that the plan deletes counts too.
		subnets := st.WithoutLeaving(g.subnetsOf(group))
		if len(subnets) == 0 {
			continue
		}
		spans := slices.ContainsFunc(env.Common.Tables.AuroraPrefixes, hasPrefix)
		for _, source := range []*graph.Dict{st.OriginalMeta, st.Meta} {
			v := source.GetDict(db).Get("multi_az")
			yes := graph.PyEqual(v, graph.Bool(true)) || v == graph.Str("true") || v == graph.Str("True")
			if yes && st.Corrects(enrich.KW129) && isUnknown(st, db, "multi_az") {
				yes = false
				st.MarkCorrected(enrich.KW129)
			}
			spans = spans || yes
		}
		for _, subnet := range g.subnets {
			st.RemoveLink(subnet, db)
		}
		if spans && len(subnets) > 1 {
			spreadDatabase(st, db, subnets)
			continue
		}
		for _, vpc := range handlers.BoxesAbove(st, subnets[0], "aws_vpc", "aws_az") {
			st.Graph.Get(vpc).AppendNew(db)
		}
	}
}

func spreadDatabase(st *enrich.State, db string, subnets []string) {
	var copies []string
	for i, subnet := range subnets {
		numbered := fmt.Sprintf("%s~%d", db, i+1)
		copies = append(copies, numbered)
		copyNode(st, db, numbered, st.Graph.Get(db).Slice())
		st.Graph.Get(subnet).Append(numbered)
	}
	for _, links := range st.Graph.All() {
		if links.Remove(db) {
			links.AppendNew(copies...)
		}
	}
	st.DeleteNode(db, false, false)
}

func findSubnetGroups(st *enrich.State) *subnetGroups {
	g := &subnetGroups{st: st, subnetByID: map[string]string{}, byName: map[string]string{}}
	addGroup := func(node string) {
		if strings.HasPrefix(baseName(node), "aws_db_subnet_group.") && !slices.Contains(g.groups, node) {
			g.groups = append(g.groups, node)
		}
	}
	for node := range st.Graph.All() {
		addGroup(node)
		if strings.HasPrefix(baseName(node), "aws_subnet.") {
			g.subnets = append(g.subnets, node)
			if id, ok := knownValue(st, node, "id").(graph.Str); ok {
				g.subnetByID[string(id)] = node
			}
		}
	}
	// The original's order of groups changes with Python's hash seed
	for node := range st.Meta.All() {
		addGroup(node)
	}
	for _, group := range g.groups {
		if name, ok := knownValue(st, group, "name").(graph.Str); ok && !strings.HasPrefix(string(name), "${") {
			g.byName[string(name)] = group
		}
	}
	return g
}

// subnetsOf returns the subnets of a group: by id, else by the subnets its
// source names.
func (g *subnetGroups) subnetsOf(group string) []string {
	found := graph.NewNames()
	for _, source := range []*graph.Dict{g.st.OriginalMeta, g.st.Meta} {
		if ids := source.GetDict(group).GetList("subnet_ids"); ids != nil {
			for _, item := range ids.Items {
				id, _ := asKey(item)
				if s := g.subnetByID[id]; s != "" {
					found.AppendNew(s)
				}
			}
		}
		if found.Len() > 0 {
			return found.Slice()
		}
	}
	text := ""
	if v := knownValue(g.st, group, "subnet_ids"); graph.Truthy(v) {
		text = graph.PyStr(v)
	}
	for _, ref := range subnetReference.FindAllString(text, -1) {
		for _, s := range g.subnets {
			if base := baseName(s); base == ref || strings.HasPrefix(base, ref+"[") {
				found.AppendNew(s)
			}
		}
	}
	return found.Slice()
}

// groupOf returns the group that points at the database or that it names, or "".
func (g *subnetGroups) groupOf(db string) string {
	for _, group := range g.groups {
		if g.st.Graph.Get(group).Contains(db) {
			return group
		}
	}
	name, ok := knownValue(g.st, db, "db_subnet_group_name").(graph.Str)
	if !ok {
		return ""
	}
	if ref := subnetGroupReference.FindString(string(name)); ref != "" {
		for _, group := range g.groups {
			if baseName(group) == ref {
				return group
			}
		}
	}
	return g.byName[string(name)]
}
