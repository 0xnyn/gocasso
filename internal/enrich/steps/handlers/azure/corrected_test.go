package azurehandlers

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// KW-139: two grants of one role on one thing give one label.
func TestLabelsOfRepeatedGrants(t *testing.T) {
	t.Parallel()
	for want, set := range map[int]enrich.Corrections{2: enrich.CompatCorrections(), 1: enrich.CompatCorrections().With(enrich.KW139)} {
		const identity, account = "azurerm_user_assigned_identity.app", "azurerm_storage_account.data"
		grant := func() *graph.Dict {
			d := &graph.Dict{}
			d.Set("principal_id", graph.Str("${azurerm_user_assigned_identity.app.principal_id}"))
			d.Set("scope", graph.Str("${azurerm_storage_account.data.id}"))
			d.Set("role_definition_name", graph.Str("Reader"))
			return d
		}
		detection := &graph.Dict{}
		detection.Set("primary_provider", graph.Str("azure"))
		st := &enrich.State{Graph: graph.NewGraph(), Meta: &graph.Dict{}, OriginalMeta: &graph.Dict{}, Resources: &graph.Dict{}, ProviderDetection: detection}
		for _, node := range []string{identity, account, "azurerm_role_assignment.a", "azurerm_role_assignment.b"} {
			st.Graph.SetLinks(node)
			st.Meta.Set(node, &graph.Dict{})
		}
		st.Meta.Set("azurerm_role_assignment.a", grant())
		st.Meta.Set("azurerm_role_assignment.b", grant())
		env, err := enrich.NewEnv(st)
		if err != nil {
			t.Fatal(err)
		}
		st.UseCorrections(set)
		handlePermissionLinks(st, env)
		if got := len(st.NodeMeta(identity).GetList("edge_labels").Items); got != want || !st.Graph.Get(identity).Contains(account) {
			t.Errorf("%d labels, want %d; links %v", got, want, st.Graph.Get(identity).Slice())
		}
	}
}
