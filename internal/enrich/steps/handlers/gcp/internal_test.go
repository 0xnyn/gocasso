package gcphandlers

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

func managedGroup(size graph.Value) *enrich.State {
	const igm = "google_compute_instance_group_manager.g"
	st := &enrich.State{Graph: graph.NewGraph(), Meta: &graph.Dict{}, OriginalMeta: &graph.Dict{}}
	st.Graph.SetLinks("google_compute_subnetwork.s", "google_compute_instance_template.t")
	st.Graph.SetLinks(igm, "google_compute_instance_template.t")
	plan := &graph.Dict{}
	plan.Set("target_size", size)
	st.OriginalMeta.Set(igm, plan)
	return st
}

// Sizes that a JSON fixture cannot hold: int() of infinity is an OverflowError,
// which the original does not catch, and of NaN a ValueError, which it does.
func TestTargetSizeOutOfJSON(t *testing.T) {
	t.Parallel()
	step := handlers.Guard(linkIGMsToSubnetZones)
	if err := step(t.Context(), managedGroup(graph.Float(math.Inf(1))), enrich.Env{}); err == nil {
		t.Error("infinity is a size")
	}
	st := managedGroup(graph.Float(math.NaN()))
	if err := step(t.Context(), st, enrich.Env{}); err != nil || st.Graph.Len() != 3 {
		t.Errorf("NaN: %v, nodes %v", err, st.Graph.Keys())
	}
}

// The size comes from the plan and nothing bounds it, so the loop must end with
// the context.
func TestHugeTargetSizeCanBeCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, size := range []graph.Value{graph.Int(math.MaxInt64), graph.Str("1" + strings.Repeat("0", 30))} {
		if err := linkIGMsToSubnetZones(ctx, managedGroup(size), enrich.Env{}); !errors.Is(err, context.Canceled) {
			t.Errorf("size %s: %v", graph.PyStr(size), err)
		}
	}
}

func TestMissingSubnetIsReported(t *testing.T) {
	t.Parallel()
	st := managedGroup(graph.Int(1))
	st.OriginalGraph = st.Graph.Clone()
	st.Graph.Delete("google_compute_subnetwork.s")
	var got []enrich.Warning
	env := enrich.Env{Warnings: func(w enrich.Warning) { got = append(got, w) }}
	if err := linkIGMsToSubnetZones(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	const want = "Skipping zone creation for IGM google_compute_instance_group_manager.g: subnet google_compute_subnetwork.s " +
		"not found in graphdict. This prevents FR-008a violation (zones without subnet parent)"
	if len(got) != 1 || got[0].Message != want || got[0].Step != "handle_special_resources" {
		t.Errorf("warnings %q", got)
	}
}
