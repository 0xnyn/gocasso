package rules

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// knownUndrawable lists, sorted, the types that upstream's tables expect to be
// drawn but that have neither an icon nor a container class. Upstream draws a
// node without an icon as a labelled generic box, and leaves out a container
// without a class. Checked against the classes upstream's drawing module loads.
func knownUndrawable(provider string) []string {
	switch provider {
	case "aws":
		return []string{
			"aws_autoscaling_policy", // node that scaling policies are merged into
			"aws_secretsmanager",     // SHARED_SERVICES entry that is only a prefix
			"aws_volume_attachment",  // in ALWAYS_DRAW_LINE
			"tv_aws_device",          // has a class in a package that is not loaded
		}
	case "azure":
		return []string{
			"azurerm_load_balancer",         // not a Terraform type; the real one is azurerm_lb
			"azurerm_sql_database_basic",    // variant without an icon
			"azurerm_sql_database_standard", // variant without an icon
			"tv_azure_users",                // misspelt tv_azurerm_users, from the DNS zone's rule
		}
	case "gcp":
		return []string{
			"google_compute_instance_n1", // variant without an icon
			"google_compute_instance_n2", // variant without an icon
			"tv_gcp_internet",            // linked to external addresses
		}
	}
	return nil
}

// validateDrawable checks that what the tables put in a diagram can be drawn:
// boxes have a container class, other types an icon or a class.
func validateDrawable(out *problems, p *Provider, shared *model.Common, table *icons.Table) {
	boxes, nodes := drawnTypes(p, shared)
	var missing []string
	note := func(resourceType string) {
		if !slices.Contains(missing, resourceType) {
			missing = append(missing, resourceType)
		}
	}
	for _, box := range boxes {
		if table.Container(box) == nil {
			note(box)
		}
	}
	for _, node := range nodes {
		if _, ok := table.IconPath(node); !ok && table.Container(node) == nil {
			note(node)
		}
	}
	slices.Sort(missing)
	if known := knownUndrawable(p.Name); !slices.Equal(missing, known) {
		out.add("types with no icon or container class are %q, expected %q", missing, known)
	}
}

// drawnTypes collects the types that the tables create or single out for
// drawing: complete type names only, not the prefixes that other tables match
// with.
func drawnTypes(p *Provider, shared *model.Common) (boxes, nodes []string) {
	t := &p.Tables
	boxes = append(boxes, t.GroupNodes...)
	boxes = append(boxes, t.LogicalGroupNodes...)
	for _, s := range t.SimplifiedSummary {
		boxes = append(boxes, typeOf(s.Box))
		nodes = append(nodes, s.Types...)
	}
	for i := range p.Handlers {
		for j := range p.Handlers[i].Transformations {
			step := &p.Handlers[i].Transformations[j]
			if name, ok := step.Param("group_name").(model.String); ok {
				boxes = append(boxes, typeOf(string(name)))
			}
		}
	}

	nodes = append(nodes, t.OuterNodes...)
	nodes = append(nodes, t.PermissionSources...)
	nodes = append(nodes, t.LoadBalancerComponents...)
	nodes = append(nodes, t.SimplifiedGatewayTypes...)
	nodes = append(nodes, t.SimplifiedInternetGatewayTypes...)
	nodes = append(nodes, t.SimplifiedComputeTypes...)
	nodes = append(nodes, t.SharedServices...)
	nodes = append(nodes, t.AlwaysDrawLine...)
	for _, m := range t.MultiInstancePatterns {
		nodes = append(nodes, m.ResourceTypes...)
	}
	for _, c := range t.ConsolidatedNodes {
		nodes = append(nodes, typeOf(c.ResourceName))
	}
	for _, a := range t.AutoAnnotations {
		for _, link := range a.Link {
			nodes = append(nodes, typeOf(link))
		}
	}
	for _, v := range t.NodeVariants {
		nodes = append(nodes, v.Type)
		for _, c := range v.Choices {
			nodes = append(nodes, c.Type)
		}
	}
	for _, r := range shared.RenamedTypes {
		if slices.ContainsFunc(p.Prefixes(), func(prefix string) bool { return strings.HasPrefix(r.Key, prefix) }) {
			nodes = append(nodes, r.Key)
		}
	}
	if p.Name == "aws" {
		for _, pair := range shared.Tables.AgentCoreTypes {
			nodes = append(nodes, pair.Value)
		}
	}
	return boxes, nodes
}

// typeOf returns the type of an address without a module path.
func typeOf(address string) string {
	resourceType, _, _ := strings.Cut(address, ".")
	return resourceType
}
