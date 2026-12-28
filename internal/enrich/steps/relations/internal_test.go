package relations

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

func decode(t *testing.T, text string) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict)
}

// TestCIDRAgainstReference checks what Python's ipaddress makes of odd values.
func TestCIDRAgainstReference(t *testing.T) {
	data, err := os.ReadFile("testdata/cidr.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Networks, Addresses []*string
		Overlaps            [][]bool
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	check := func(v graph.Value, n network, ok bool, want *string) {
		t.Helper()
		if ok != (want != nil) || ok && n.String() != *want {
			t.Errorf("%s: got %v, %v", graph.PyRepr(v), n, ok)
		}
	}
	input := decode(t, string(data))
	values := input.GetList("values").Items
	for i, v := range values {
		n, ok := cidrNetwork(v)
		check(v, n, ok, want.Networks[i])
		for j, w := range values {
			o, okO := cidrNetwork(w)
			if got := ok && okO && n.overlaps(o); got != want.Overlaps[i][j] {
				t.Errorf("%s overlaps %s: got %v", graph.PyRepr(v), graph.PyRepr(w), got)
			}
		}
	}
	for i, v := range input.GetList("numbers").Items {
		n, ok := ipNetwork(v)
		check(v, n, ok, want.Addresses[i])
	}
}

// The tests below are the reference's own: test_unknown_id_matching.py,
// test_module_scope_matching.py, TestDictGenerator.

func TestIsConcrete(t *testing.T) {
	for _, tt := range []struct {
		value graph.Value
		want  bool
	}{
		{graph.Str("vpc-0prod"), true},
		{graph.Str("/subscriptions/x/virtualNetworks/vnet-a"), true},
		{graph.Bool(true), false},
		{graph.Str("True"), false},
		{graph.Str("${aws_vpc.this.id}"), false},
		{graph.Str(`"" `), false},
		{graph.Str("   "), false},
		{graph.Str(""), false},
	} {
		if got := isConcrete(tt.value); got != tt.want {
			t.Errorf("%s: got %v", graph.PyRepr(tt.value), got)
		}
	}
}

func TestIdentifyInstance(t *testing.T) {
	const prod, dev = `aws_vpc.this["prod"]`, `aws_vpc.this["dev"]`
	const unknown = `{"aws_vpc.this[\"prod\"]": {"id": true}, "aws_vpc.this[\"dev\"]": {"id": true}, "aws_subnet.web": {"vpc_id": true}}`
	for _, tt := range []struct {
		name, meta, plan string
		candidates       []string
		want             string
	}{
		{"reference", `{"aws_subnet.web": {"vpc_id": "${aws_vpc.this[\"prod\"].id}"}}`, unknown, []string{prod, dev}, prod},
		{"other reference", `{"aws_subnet.web": {"vpc_id": "${aws_vpc.this[\"dev\"].id}"}}`, unknown, []string{prod, dev}, dev},
		{"no key", `{"aws_subnet.web": {"vpc_id": "${aws_vpc.this.id}"}}`, unknown, []string{prod, dev}, ""},
		{
			"unknown marker", `{}`,
			`{"aws_vpc.this[\"prod\"]": {"id": "True"}, "aws_vpc.this[\"dev\"]": {"id": "True"}, "aws_subnet.web": {"vpc_id": "True"}}`,
			[]string{prod, dev},
			"",
		},
		{
			"literal id", `{}`,
			`{"aws_vpc.imported": {"id": "vpc-0abc"}, "aws_vpc.this[\"dev\"]": {"id": true}, "aws_subnet.web": {"vpc_id": "vpc-0abc"}}`,
			[]string{"aws_vpc.imported", dev},
			"aws_vpc.imported",
		},
		{
			"plan before source", `{"aws_subnet.web": {"vpc_id": "${aws_vpc.other.id}"}}`,
			`{"aws_vpc.imported": {"id": "vpc-real"}, "aws_vpc.other": {"id": "vpc-other"}, "aws_subnet.web": {"vpc_id": "vpc-real"}}`,
			[]string{"aws_vpc.imported", "aws_vpc.other"},
			"aws_vpc.imported",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := scanner{State: &enrich.State{Meta: decode(t, tt.meta), OriginalMeta: decode(t, tt.plan)}}
			if got := s.identifyInstance(tt.candidates, "aws_subnet.web"); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReferencesKeepToTheirModuleInstance(t *testing.T) {
	const bucket = "${aws_s3_bucket.this.id}"
	nodes := []string{
		"module.shared.aws_s3_bucket.this", `module.team["a"].aws_s3_bucket.this`,
		`module.team["b"].aws_s3_bucket.this`, "module.shared.aws_s3_bucket_versioning.this",
	}
	for _, tt := range []struct {
		param, source string
		nodes, want   []string
	}{
		{bucket, `module.team["a"].aws_s3_bucket_versioning.this`, nodes, nodes[1:2]},
		{bucket, "module.shared.aws_s3_bucket_versioning.this", nodes, nodes[:1]},
		{
			bucket, "aws_s3_bucket_policy.this",
			append(slices.Clone(nodes), "aws_s3_bucket.this", "aws_s3_bucket_policy.this"),
			[]string{"aws_s3_bucket.this"},
		},
		{"${aws_kms_key.main.arn}", nodes[1], []string{"aws_kms_key.main", nodes[1]}, []string{"aws_kms_key.main"}},
		{
			"${module.vpc.aws_subnet.private.id}", "aws_instance.web",
			[]string{"module.vpc.aws_subnet.private", "aws_instance.web"},
			[]string{"module.vpc.aws_subnet.private"},
		},
	} {
		if got := findMatchingResources(tt.param, tt.nodes, tt.source); !slices.Equal(got, tt.want) {
			t.Errorf("%s in %s: got %q, want %q", tt.param, tt.source, got, tt.want)
		}
	}
}

func TestLeafPaths(t *testing.T) {
	var got []string
	for path := range leafPaths(decode(t, `{"a": {"b": 1}, "c": [2, {"d": 3}, [4, 5]], "e": [], "f": {}, "g": null}`)) {
		got = append(got, graph.PyStr(graph.NewList(path...)))
	}
	want := []string{"['a', 'b', 1]", "['c', 2]", "['c', 'd', 3]", "['c', [4, 5]]", "['g', None]"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDirectReferencePattern(t *testing.T) {
	azure := directReferencePattern([]string{"azurerm_", "azuread_", "azapi_"})
	if azure.MatchString("module.a.azurerm_subnet.b") || !azure.MatchString("module.a.azapi_resource.b") {
		t.Error("only the last prefix should match whole types, as upstream")
	}
}
