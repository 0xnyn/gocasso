package overlay_test

import (
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
)

// change reads one resource change.
func change(t *testing.T, more, body string) overlay.Change {
	t.Helper()
	st := &enrich.State{Plan: dict(t, `{"resource_changes":[{"address":"a_b.c","mode":"managed"`+more+`,"change":`+body+`}]}`)}
	d := overlay.ReadPlan(st, overlay.NewRedactor(st, false))
	if len(d.Changes) != 1 {
		t.Fatalf("%d changes", len(d.Changes))
	}
	return d.Changes[0]
}

func TestPlanActions(t *testing.T) {
	t.Parallel()
	for actions, want := range map[string]string{
		`["no-op"]`: "no change", `["read"]`: "read ", `["create"]`: "create +", `["update"]`: "update ~", `["delete"]`: "delete -",
		`["delete","create"]`: "replace ±", `["create","delete"]`: "replace ±", `["forget"]`: "forget .", `["create","forget"]`: "replace ±",
		`["something-new"]`: "update ~",
	} {
		a := change(t, "", `{"actions":`+actions+`}`).Action
		if got := strings.TrimSpace(a.String() + " " + a.Mark().Text); got != strings.TrimSpace(want) {
			t.Errorf("%s: %s, want %s", actions, got, want)
		}
	}
}

func TestPlanAttributes(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"nested": {
			`{"actions":["update"],"before":{"l":[{"p":1,"q":2}],"m":{"a.b":1,"c":2}},"after":{"l":[{"p":1,"q":3}],"m":{"a.b":2,"c":2}}}`,
			[]string{`l[0].q: 2 → 3`, `m["a.b"]: 1 → 2`},
		},
		"another length": {
			`{"actions":["update"],"before":{"l":[1]},"after":{"l":[1,2]}}`,
			[]string{`l: [1] → [1, 2]`},
		},
		"null and missing are the same": {`{"actions":["update"],"before":{"a":null},"after":{"b":null}}`, nil},
		"unknown, as Terraform writes it": {
			`{"actions":["update"],"before":{"id":"x","d":[{"i":"j","n":1}]},"after":{"d":[{"n":2}]},"after_unknown":{"id":true,"d":[{"i":true}]}}`,
			[]string{`d[0].i: "j" → (known after apply)`, `d[0].n: 1 → 2`, `id: "x" → (known after apply)`},
		},
		"unknown, as package build leaves it": {
			`{"actions":["update"],"before":{"id":"x","d":[{"i":"j"}]},"after":{"id":true,"d":[{"i":true}],"module":"main"},"after_unknown":{"id":true,"d":[{"i":true}]}}`,
			[]string{`d: [{"i": "j"}] → (known after apply)`, `id: "x" → (known after apply)`},
		},
		"a secret on one side only": { // both sides are hidden
			`{"actions":["update"],"before":{"v":"was-public","w":{"k":"one-secret"}},"after":{"v":"now-secret","w":null},"before_sensitive":{"w":true},"after_sensitive":{"v":true}}`,
			[]string{`v: (sensitive) → (sensitive)`, `w: (sensitive) → null`},
		},
		"a secret by its name, and its copy": {
			`{"actions":["update"],"before":{"password":"hunter-one","url":"x"},"after":{"password":"hunter-two","url":"db:hunter-two@h"},"after_sensitive":{"password":true}}`,
			[]string{`password: (sensitive) → (sensitive)`, `url: "x" → "db:(sensitive)@h"`},
		},
		"replaced": {
			`{"actions":["delete","create"],"before":{"a":[{"b":1}],"ab":1},"after":{"a":[{"b":2}],"ab":2},"replace_paths":[["a",0,"b"]]}`,
			[]string{`a[0].b: 1 → 2 (forces replacement)`, `ab: 1 → 2`},
		},
		"created": {`{"actions":["create"],"before":null,"after":{"a":1}}`, nil},
	} {
		var got []string
		for _, a := range change(t, "", tt.body).Attributes {
			got = append(got, a.Path+": "+a.Text())
		}
		equal(t, name, got, tt.want...)
	}
}

func TestMovedImportedDeposed(t *testing.T) {
	t.Parallel()
	c := change(t, `,"previous_address":"a_b.old"`, `{"actions":["no-op"],"importing":{"id":"i-1"}}`)
	if c.PreviousAddress != "a_b.old" || c.ImportID != "i-1" {
		t.Errorf("%+v", c)
	}
	for _, order := range []string{
		`{"address":"a_b.c","mode":"managed","change":{"actions":["no-op"]}},{"address":"a_b.c","deposed":"1","mode":"managed","change":{"actions":["delete"]}}`,
		`{"address":"a_b.c","deposed":"1","mode":"managed","change":{"actions":["delete"]}},{"address":"a_b.c","mode":"managed","change":{"actions":["no-op"]}}`,
	} {
		st := &enrich.State{Plan: dict(t, `{"resource_changes":[`+order+`]}`)}
		d := overlay.ReadPlan(st, overlay.NewRedactor(st, false))
		if len(d.Changes) != 1 || d.Changes[0].Action != overlay.NoOp || d.Changes[0].Deposed != 1 {
			t.Errorf("%+v", d.Changes)
		}
	}
}

// A graph file has no plan.
func TestNoPlan(t *testing.T) {
	t.Parallel()
	st := &enrich.State{Graph: graph.NewGraph()}
	d := overlay.ReadPlan(st, overlay.NewRedactor(st, false))
	if len(d.Changes) != 0 || d.Summary() != "no resources in the plan" || len(d.Place(overlay.NewPlanIndex(st, nil)).Actions) != 0 {
		t.Errorf("%+v", d)
	}
}

// A state from before a "moved" block has the resource under its old address.
func TestDriftOfMoved(t *testing.T) {
	t.Parallel()
	st := &enrich.State{Plan: dict(t, `{"resource_changes":[
		{"address":"a_b.new","previous_address":"a_b.old","mode":"managed","change":{"actions":["no-op"],"after":{"x":1}}},
		{"address":"data.a_b.d","mode":"data","change":{"actions":["read"]}}]}`)}
	r := overlay.NewRedactor(st, false)
	for x, want := range map[string]string{"1": "1 in sync, 0 differ", "2": "0 in sync, 1 differ"} {
		state, err := overlay.ReadState("s", []byte(`{"format_version":"1.0","values":{"root_module":{"resources":[
			{"address":"a_b.old","mode":"managed","values":{"x":`+x+`}}]}}}`), r)
		if err != nil {
			t.Fatal(err)
		}
		d, err := overlay.ReadDrift(st, state, r)
		if err != nil || !strings.HasPrefix(d.Summary(), want+", 0 only in the state, 0 only in the configuration") {
			t.Errorf("%s, %v", d.Summary(), err)
		}
	}
}
