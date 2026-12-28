package awshandlers

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The disconnect list is empty for AWS, so no recorded case can show this part
// of step 3.
func TestSpecialCasesDisconnect(t *testing.T) {
	t.Parallel()
	env := newEnv(t)
	env.Rules.Tables.DisconnectList = []string{"_b"}
	st := &enrich.State{Graph: graph.NewGraph()}
	st.Graph.SetLinks("aws_a.x", "aws_b.x")
	st.Graph.SetLinks("module.m.aws_b.x", "aws_a.x")
	handleSpecialCases(st, env)
	if a, b := st.Graph.Get("aws_a.x"), st.Graph.Get("module.m.aws_b.x"); a.Len() != 1 || b.Len() != 0 {
		t.Errorf("links left: %v and %v", a.Slice(), b.Slice())
	}
}

// What int() does to values that JSON fixtures cannot hold.
func TestPyInt(t *testing.T) {
	t.Parallel()
	for _, v := range []graph.Value{graph.Float(math.Inf(1)), graph.Float(math.NaN()), nil, graph.NewList(), graph.Str("1__0"), graph.Str("")} {
		if n, ok := pyInt(v); ok {
			t.Errorf("int(%s) = %s", graph.PyRepr(v), graph.PyRepr(n))
		}
	}
	for want, v := range map[graph.Int]graph.Value{0: graph.Bool(false), 1: graph.Bool(true), -2: graph.Float(-2.9), 10: graph.Str("1_0\n")} {
		if n, ok := pyInt(v); !ok || n != want {
			t.Errorf("int(%s) = %v, want %d", graph.PyRepr(v), n, want)
		}
	}
	big, ok := pyInt(graph.Float(1e30))
	if !ok || graph.PyRepr(big) != "1000000000000000019884624838656" {
		t.Errorf("int(1e30) = %s", graph.PyRepr(big))
	}
	if !greater(big, graph.Int(1)) || greater(graph.Int(1), big) {
		t.Error("large numbers compare wrongly")
	}
}

// KW-123: a gateway in module.empty, or a runtime called random, has a label like
// any other.
func TestLabelsOfAgentCore(t *testing.T) {
	t.Parallel()
	env := newEnv(t)
	for _, set := range []enrich.Corrections{enrich.CompatCorrections(), enrich.DefaultCorrections()} {
		const plain, special = "aws_bedrockagentcore_gateway.tools", "module.empty.aws_bedrockagentcore_gateway.random_tools"
		st := &enrich.State{Graph: graph.NewGraph(), Meta: &graph.Dict{}, Extras: &graph.Dict{}}
		st.UseCorrections(set)
		for _, node := range []string{plain, special} {
			st.Graph.SetLinks(node)
			attrs := &graph.Dict{}
			attrs.Set("protocol_type", graph.Str("MCP"))
			st.Meta.Set(node, attrs)
		}
		handleAgentCoreLabels(st, env)
		label := func(node string) string {
			text, _ := st.Annotations.GetDict("update").GetDict(node).GetStr("label")
			return text
		}
		corrected := set.Has(enrich.KW123)
		if got := label(special); strings.HasPrefix(got, "  (") == corrected || corrected && !strings.Contains(got, "Gateway") {
			t.Errorf("corrected %t: label %q", corrected, got)
		}
		if !strings.Contains(label(plain), "Tools") {
			t.Errorf("corrected %t: label %q", corrected, label(plain))
		}
		if slices.Contains(st.CorrectionReport().Changed, enrich.KW123) != corrected {
			t.Errorf("changed %v", st.CorrectionReport().Changed)
		}
	}
}
