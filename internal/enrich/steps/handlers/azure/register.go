package azurehandlers

import (
	"context"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
)

const provider = "azure"

// change is a ported function: it changes the state in place, and where the
// original would raise it uses [handlers.Raise].
type change func(st *enrich.State, env enrich.Env)

func (c change) step() enrich.Step {
	return func(_ context.Context, st *enrich.State, env enrich.Env) error {
		c(st, env)
		return nil
	}
}

// Register adds the Azure functions to a registry: those that handler entries
// name today, and the others that they could name upstream, which are all public
// functions that take the state and return it.
func Register(reg handlers.Registry) {
	reg.RegisterSteps(provider, change(handleSpecialCases).step(), change(matchResources).step())
	for _, f := range []struct {
		name string
		run  change
	}{
		{"handle_special_cases", handleSpecialCases},
		{"azure_handle_vnet", handleVNet},
		{"azure_handle_nsg", handleNSG},
		{"match_resources", matchResources},
		{"create_vm_zone_containers", createVMZoneContainers},
		{"create_zone_containers", createZoneContainers},
		{"place_vms_in_subnets", placeVMsInSubnets},
		{"azure_handle_permission_links", handlePermissionLinks},
	} {
		reg.Register(provider, f.name, f.run.step())
	}
}

// handleSpecialCases is step 3 for Azure: it removes the links from every node
// whose name contains a type of the disconnect list.
//
// Upstream quirk (KW-32): the later steps find the same links again in the attributes
// (KW-32).
func handleSpecialCases(st *enrich.State, env enrich.Env) {
	for node := range st.Graph.All() {
		for _, d := range env.Rules.Tables.DisconnectList {
			if strings.Contains(node, d) {
				st.Graph.SetLinks(node)
			}
		}
	}
}

// matchResources is step 16 for Azure. The order matters: machines get their
// zone boxes inside the subnets they were placed in.
func matchResources(st *enrich.State, env enrich.Env) {
	placeVMsInSubnets(st, env)
	createVMZoneContainers(st, env)
	createZoneContainers(st, env)
}

// The idioms below occur all over the original.

// keysContaining is list_of_dictkeys_containing(tfdata["graphdict"], text).
func keysContaining(st *enrich.State, text string) []string {
	return st.NodesLike(text)
}

// subnetsOf returns the subnets in the graph.
//
// Upstream quirk (KW-138): every type that contains azurerm_subnet counts as one, unless
// "association" occurs in the node's name; so a subnet named "association" does
// not, and an azurerm_subnet_service_endpoint_storage_policy does.
func subnetsOf(st *enrich.State) []string {
	return slices.DeleteFunc(keysContaining(st, "azurerm_subnet"), func(s string) bool {
		return strings.Contains(s, "association")
	})
}

// containsAny reports whether one of the texts occurs in the name.
func containsAny(name string, texts ...string) bool {
	return slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(name, t) })
}

// beforeCopy is node.split("~")[0].
func beforeCopy(node string) string {
	base, _, _ := strings.Cut(node, "~")
	return base
}
