package agents

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

func TestDraw(t *testing.T) {
	t.Parallel()
	const account = `"azurerm_cognitive_account.a": [], "azurerm_cognitive_deployment.m": ["azurerm_cognitive_account.a"]`
	for name, tt := range map[string]struct{ provider, kind, in, want string }{
		"models without agents get no box": {
			"azure", "OpenAI", `{` + account + `}`,
			`{"azurerm_cognitive_account.a": ["azurerm_cognitive_deployment.m"], "azurerm_cognitive_deployment.m": []}`,
		},
		"another kind of account is left alone": {
			"azure", "FormRecognizer", `{` + account + `}`, `{` + account + `}`,
		},
		"one box in each resource group": {
			"azure", "AIServices",
			`{"azurerm_resource_group.r": ["azurerm_ai_foundry.h", "azurerm_ai_foundry_project.p"],
			  "azurerm_resource_group.s": ["azurerm_ai_foundry.i", "azurerm_ai_foundry_project.q"],
			  "azurerm_ai_foundry.h": [], "azurerm_ai_foundry.i": [],
			  "azurerm_ai_foundry_project.p": ["azurerm_ai_foundry.h"], "azurerm_ai_foundry_project.q": ["azurerm_ai_foundry.i"]}`,
			`{"azurerm_resource_group.r": ["azurerm_group.ai_foundry"], "azurerm_resource_group.s": ["azurerm_group.ai_foundry_s"],
			  "azurerm_ai_foundry.h": ["azurerm_ai_foundry_project.p"], "azurerm_ai_foundry.i": ["azurerm_ai_foundry_project.q"],
			  "azurerm_ai_foundry_project.p": [], "azurerm_ai_foundry_project.q": [],
			  "azurerm_group.ai_foundry": ["azurerm_ai_foundry.h", "azurerm_ai_foundry_project.p"],
			  "azurerm_group.ai_foundry_s": ["azurerm_ai_foundry.i", "azurerm_ai_foundry_project.q"]}`,
		},
		"an endpoint that no agent uses stays outside": {
			"gcp", "",
			`{"google_vertex_ai_reasoning_engine.a": ["google_discovery_engine_data_store.d"], "google_discovery_engine_data_store.d": [], "google_vertex_ai_endpoint.e": []}`,
			`{"google_vertex_ai_reasoning_engine.a": ["google_discovery_engine_data_store.d"], "google_discovery_engine_data_store.d": [], "google_vertex_ai_endpoint.e": [],
			  "tv_gcp_logical_group.vertex_ai_agents": ["google_vertex_ai_reasoning_engine.a", "google_discovery_engine_data_store.d"]}`,
		},
		"one agent alone needs no box": {
			"gcp", "", `{"google_vertex_ai_reasoning_engine.a": []}`, `{"google_vertex_ai_reasoning_engine.a": []}`,
		},
	} {
		for _, on := range []bool{true, false} {
			decode := func(text string) graph.Value {
				v, err := graph.DecodeJSON([]byte(text))
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			g, err := graph.FromValue(decode(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			p, err := rules.Lookup(tt.provider)
			if err != nil {
				t.Fatal(err)
			}
			meta, attrs := &graph.Dict{}, &graph.Dict{}
			attrs.Set("kind", graph.Str(tt.kind))
			meta.Set("azurerm_cognitive_account.a", attrs)
			st := &enrich.State{Graph: g, Meta: meta}
			want := tt.in
			if on {
				st.UseCorrections(enrich.Corrections{}.With(enrich.KW198))
				want = tt.want
			}
			if err := Draw(t.Context(), st, enrich.Env{Rules: p}); err != nil {
				t.Fatal(err)
			}
			if got := g.ToValue(); !graph.PyEqual(got, decode(want)) {
				t.Errorf("%s, on %t:\n got %s\nwant %s", name, on, graph.PyRepr(got), want)
			}
			if changed := len(st.CorrectionReport().Changed) > 0; changed != (on && tt.in != tt.want) {
				t.Errorf("%s, on %t: reported %t", name, on, changed)
			}
		}
	}
}
