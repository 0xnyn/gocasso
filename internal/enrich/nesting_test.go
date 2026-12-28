package enrich

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

func finished(t *testing.T, original, now string) string {
	t.Helper()
	read := func(text string) *graph.Graph {
		v, err := graph.DecodeJSON([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		g, err := graph.FromValue(v)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	st, err := FromDict(&graph.Dict{})
	if err != nil {
		t.Fatal(err)
	}
	st.Graph, st.OriginalGraph, st.Meta = read(now), read(original), &graph.Dict{}
	st.UseCorrections(DefaultCorrections())
	provider, err := graph.ProviderOfGraph(st.Graph)
	if err != nil {
		t.Fatal(err)
	}
	st.ProviderDetection = &graph.Dict{}
	st.ProviderDetection.Set("primary_provider", graph.Str(provider))
	Finish(st)
	return string(graph.EncodeJSON(st.Graph.ToValue(), graph.JSONFormat{}))
}

// 102 in project/qa/ACCEPTANCE-2.md: of two boxes that list each other the one that
// depends on the other is inside, and if the code does not say, the inner kind,
// whatever their names.
func TestBoxesInEachOther(t *testing.T) {
	t.Parallel()
	const both = `{"google_container_cluster.z": ["google_container_node_pool.a"], "google_container_node_pool.a": ["google_container_cluster.z"]}`
	const want = `{"google_container_cluster.z": ["google_container_node_pool.a"], "google_container_node_pool.a": []}`
	for name, original := range map[string]string{
		"the code says":      `{"google_container_cluster.z": ["google_container_node_pool.a"]}`,
		"the code is silent": `{"google_container_cluster.z": []}`,
	} {
		if got := finished(t, original, both); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// KW-133: security groups that hold nothing but each other go, as those that hold
// nothing do.
func TestIdleGroups(t *testing.T) {
	t.Parallel()
	got := finished(t, `{"aws_vpc.v": []}`, `{"aws_vpc.v": ["aws_security_group.a~1", "aws_subnet.s"], "aws_security_group.a~1": ["aws_security_group.b"],
		"aws_security_group.b": [], "aws_security_group.a_b": ["aws_instance.i"], "aws_instance.i": [], "aws_subnet.s": ["aws_security_group.a_b"]}`)
	want := `{"aws_instance.i": [], "aws_security_group.a_b": ["aws_instance.i"], "aws_subnet.s": ["aws_security_group.a_b"], "aws_vpc.v": ["aws_subnet.s"]}`
	if got != want {
		t.Errorf("got %s", got)
	}
}
