package build_test

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

func changesOf(t *testing.T, set enrich.Corrections, text string) *enrich.State {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	st := &enrich.State{PlannedResources: v.(*graph.List), Extras: &graph.Dict{}}
	st.UseCorrections(set)
	return st
}

// KW-178: a resource that is called like a type of another provider is none of it.
func TestProviderByType(t *testing.T) {
	const plan = `[{"mode": "managed", "type": "random_id", "address": "random_id.google_key"},
		{"mode": "managed", "type": "random_id", "address": "random_id.google_name"},
		{"mode": "managed", "type": "aws_sqs_queue", "address": "aws_sqs_queue.q"}]`
	for want, set := range map[graph.Provider]enrich.Corrections{graph.GCP: {}, graph.AWS: enrich.Corrections{}.With(enrich.KW178)} {
		st := changesOf(t, set, plan)
		if got, err := build.DetectProvider(st); err != nil || got != want || len(st.CorrectionReport().Changed) != set.Len() {
			t.Errorf("%v: %s, %v, want %s", set.IDs(), got, err, want)
		}
	}
}

// KW-184: a first resource from a module whose code is not there does not make
// plan and code those of two projects.
func TestAnyResourceShowsTheProject(t *testing.T) {
	const plan = `[{"mode": "managed", "type": "random_id", "address": "module.far.random_id.x"},
		{"mode": "managed", "type": "aws_sqs_queue", "address": "aws_sqs_queue.q"}]`
	source := func(block string) *graph.Dict {
		v, err := graph.DecodeJSON([]byte(`{"/src/main.tf": [` + block + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		return v.(*graph.Dict)
	}
	for _, set := range []enrich.Corrections{{}, enrich.Corrections{}.With(enrich.KW184)} {
		st := changesOf(t, set, plan)
		st.Resources = source(`{"aws_sqs_queue": {"q": {}}}`)
		if err := build.CheckConsistency(st); (err == nil) != set.Has(enrich.KW184) || len(st.CorrectionReport().Changed) != set.Len() {
			t.Errorf("%v: %v", set.IDs(), err)
		}
		st.Resources = source(`{"google_storage_bucket": {"b": {}}}`)
		if err := build.CheckConsistency(st); err == nil {
			t.Errorf("%v: a source of another cloud passes", set.IDs())
		}
	}
}
