package relations_test

import (
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/relations"
	"github.com/0xnyn/gocasso/internal/graph"
)

// These scenarios are the reference's own, from test_foreach_matching.py,
// test_dependencies.py and test_annotation_groups.py.

func run(t *testing.T, step enrich.Step, tfdata string) (*enrich.State, []enrich.Warning) {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(tfdata))
	if err != nil {
		t.Fatal(err)
	}
	st, err := enrich.FromDict(v.(*graph.Dict))
	if err != nil {
		t.Fatal(err)
	}
	env, err := enrich.NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	var warnings []enrich.Warning
	env.Warnings = func(w enrich.Warning) { warnings = append(warnings, w) }
	if err := step(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	return st, warnings
}

func wantLinks(t *testing.T, st *enrich.State, node string, want ...string) {
	t.Helper()
	if got := st.Graph.Get(node).Slice(); !slices.Equal(got, want) {
		t.Errorf("%s: got links %q, want %q", node, got, want)
	}
}

func TestForeachParentGetsItsOwnChild(t *testing.T) {
	for name, plan := range map[string]string{
		"by id": `{"aws_vpc.this[\"prod\"]": {"id": "vpc-1"}, "aws_vpc.this[\"dev\"]": {"id": "vpc-2"},
			"aws_subnet.this[\"prod-web\"]": {"vpc_id": "vpc-1"}}`,
		"by key": `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			st, warnings := run(t, relations.AddRelations, `{
				"provider_detection": {"primary_provider": "aws"}, "hidden": [],
				"graphdict": {"aws_vpc.this[\"prod\"]": [], "aws_vpc.this[\"dev\"]": [], "aws_subnet.this[\"prod-web\"]": []},
				"node_list": ["aws_vpc.this[\"prod\"]", "aws_vpc.this[\"dev\"]", "aws_subnet.this[\"prod-web\"]"],
				"meta_data": {"aws_subnet.this[\"prod-web\"]": {"vpc_id": "${aws_vpc.this[each.value.vpc].id}"}},
				"original_metadata": `+plan+`}`)
			wantLinks(t, st, `aws_vpc.this["prod"]`, `aws_subnet.this["prod-web"]`)
			wantLinks(t, st, `aws_vpc.this["dev"]`)
			if len(warnings) > 0 {
				t.Errorf("unexpected %v", warnings)
			}
		})
	}
}

func TestOneToManyReferences(t *testing.T) {
	const a, b, app = `aws_subnet.this["a"]`, `aws_subnet.this["b"]`, "aws_instance.app"
	for value, all := range map[string]bool{
		"${aws_subnet.this[*].id}":                                      true,
		"${[for s in aws_subnet.this : s.id]}":                          true,
		`${[for k, s in aws_subnet.this : s.id if k != \"c\"]}`:         true,
		"${[for cidr in aws_subnet.this[each.key].cidr_blocks : cidr]}": false,
		"aws_subnet.this": false,
	} {
		t.Run(value, func(t *testing.T) {
			st, warnings := run(t, relations.AddRelations, `{
				"provider_detection": {"primary_provider": "aws"}, "hidden": [],
				"graphdict": {"aws_subnet.this[\"a\"]": [], "aws_subnet.this[\"b\"]": [], "aws_instance.app": []},
				"node_list": ["aws_subnet.this[\"a\"]", "aws_subnet.this[\"b\"]", "aws_instance.app"],
				"meta_data": {"aws_instance.app": {"subnet_ids": ["`+value+`"]}}, "original_metadata": {}}`)
			if all {
				wantLinks(t, st, a, app)
				wantLinks(t, st, b, app)
				return
			}
			wantLinks(t, st, a)
			wantLinks(t, st, b)
			record := graph.Str("aws_instance.app -> aws_subnet.this (2 instances, none identifiable)")
			if len(warnings) != 1 || !graph.PyEqual(st.AmbiguousRefs, graph.NewList(record)) {
				t.Errorf("got %v and %s", warnings, graph.PyStr(st.AmbiguousRefs))
			}
		})
	}
}

func TestSubnetsJoinTheVPCWhoseRangeHoldsThem(t *testing.T) {
	v, err := graph.DecodeJSON([]byte(`{
		"graphdict": {"aws_vpc.main": [], "aws_subnet.inside": [], "aws_subnet.outside": [],
			"aws_subnet.unknown": [], "module.other.aws_subnet.inside": []},
		"meta_data": {"aws_vpc.main": {"cidr_block": "10.0.0.0/16"},
			"aws_subnet.inside": {"cidr_block": "10.0.1.0/24"}, "aws_subnet.outside": {"cidr_block": "172.16.0.0/24"},
			"aws_subnet.unknown": {"cidr_block": true}, "module.other.aws_subnet.inside": {"cidr_block": "10.0.2.0/24"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	st, err := enrich.FromDict(v.(*graph.Dict))
	if err != nil {
		t.Fatal(err)
	}
	relations.AddVPCImpliedRelations(st)
	wantLinks(t, st, "aws_vpc.main", "aws_subnet.inside")
}

func TestReverseIntoForcedOriginButNotOutOfGroups(t *testing.T) {
	const flow, notify, box = "aws_sfn_state_machine.flow", "aws_lambda_function.notify", "aws_group.box"
	st, _ := run(t, relations.ReverseRelations, `{"provider_detection": {"primary_provider": "aws"},
		"graphdict": {"aws_group.box": ["`+flow+`"], "`+notify+`": ["`+flow+`"], "`+flow+`": []}}`)
	wantLinks(t, st, box, flow)
	wantLinks(t, st, notify)
	wantLinks(t, st, flow, notify)
}

// A link turned by a forced destination is turned again only if its new origin
// had links already (KW-04).
func TestLinkIsTurnedTwice(t *testing.T) {
	const db = "aws_rds_cluster.db"
	for _, tt := range []struct{ links, name string }{{``, "no other link"}, {`"aws_s3_bucket.b"`, "other link"}} {
		t.Run(tt.name, func(t *testing.T) {
			st, _ := run(t, relations.ReverseRelations, `{"provider_detection": {"primary_provider": "aws"},
				"graphdict": {"aws_rds_cluster.db": ["aws_instance.web"], "aws_instance.web": [`+tt.links+`]}}`)
			web := st.Graph.Get("aws_instance.web")
			if again := !web.Contains(db); again != (tt.links != "") {
				t.Errorf("turned twice: %v; links of web %q", again, web.Slice())
			}
		})
	}
}
