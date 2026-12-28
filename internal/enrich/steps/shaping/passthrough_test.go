package shaping

import (
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/rules"
)

// Every type that the simplified view removes is decided about: it lets links
// through, or it is in this list of helpers.
func TestPassageOfEveryRemovedType(t *testing.T) {
	t.Parallel()
	helpers := []string{
		// Networks and other boxes.
		"aws_vpc", "aws_az", "tv_aws_az", "aws_subnet", "aws_account", "tv_aws_region",
		"tv_azurerm_region", "azurerm_resource_group", "azurerm_virtual_network", "azurerm_subnet", "tv_azurerm_zone",
		"tv_gcp_account", "google_project", "google_compute_network", "tv_gcp_region", "google_compute_subnetwork", "tv_gcp_zone",
		// Routing.
		"aws_route_table", "aws_route_table_association", "aws_route", "aws_default_route_table", "aws_db_subnet_group",
		"azurerm_route_table", "azurerm_subnet_route_table_association", "google_compute_route",
		// Firewalls.
		"aws_security_group", "aws_security_group_rule", "aws_default_security_group", "aws_default_network_acl",
		"azurerm_network_security_group", "azurerm_network_security_rule", "azurerm_subnet_network_security_group_association",
		"google_compute_firewall",
	}
	removed := map[string]bool{}
	for _, name := range []string{"aws", "azure", "gcp"} {
		p, err := rules.Lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range p.Tables.SimplifiedRemoveNodes {
			removed[kind] = true
			if listed := slices.Contains(helpers, kind); listed != (passageOf(kind) == helper) {
				t.Errorf("%s: in the list of helpers %t, passage %d", kind, listed, passageOf(kind))
			}
			if slices.Contains(p.Tables.GroupNodes, kind) && passageOf(kind) != helper {
				t.Errorf("%s is a box, and links go through it", kind)
			}
		}
	}
	for _, kind := range helpers {
		if !removed[kind] {
			t.Errorf("%s is not removed", kind)
		}
	}
}
