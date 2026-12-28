package engine_test

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

func TestSourceLabel(t *testing.T) {
	t.Parallel()
	for source, want := range map[string]string{ //nolint:gosec // made-up passwords
		"./infra":                               "./infra",
		"https://github.com/o/r//a?ref=v1":      "https://github.com/o/r//a?ref=v1",
		"https://me:token@github.com/o/r":       "https://github.com/o/r",
		"https://token@github.com/o/r":          "https://github.com/o/r",
		"git::https://x:y@example.com/r.git//a": "git::https://example.com/r.git//a",
		"git::ssh://git@example.com/r.git":      "git::ssh://git@example.com/r.git",
		"git@github.com:o/r.git":                "git@github.com:o/r.git",
		`C:\code\infra`:                         `C:\code\infra`,
	} {
		if got := engine.SourceLabel(source); got != want {
			t.Errorf("%s: %s", source, got)
		}
	}
}

func bucket(n int) *enrich.State {
	st := &enrich.State{Graph: graph.NewGraph(), Meta: &graph.Dict{}, Annotations: &graph.Dict{}, Extras: &graph.Dict{}}
	for i := range n {
		st.Graph.Set(fmt.Sprintf("aws_s3_bucket.b%d", i), graph.NewNames())
	}
	st.Graph.Set("aws_vpc.main", graph.NewNames()) // a box does not count
	return st
}

func TestSimplifyTip(t *testing.T) {
	t.Parallel()
	if tip := engine.SimplifyTip(bucket(60)); tip != "" {
		t.Error(tip)
	}
	if tip := engine.SimplifyTip(bucket(61)); !strings.HasPrefix(tip, "This diagram draws 61 resources. For an overview") {
		t.Error(tip)
	}
}

func TestAdvice(t *testing.T) {
	t.Parallel()
	for text, err := range map[string]error{
		"--timeout 1h": fmt.Errorf("x: %w", context.DeadlineExceeded),
		"Install it:":  fmt.Errorf("git clone: %w: ", &exec.Error{Name: "git", Err: exec.ErrNotFound}),
	} {
		if got := engine.Advice(err); !strings.Contains(got, text) {
			t.Errorf("%v: %q", err, got)
		}
	}
	if got := engine.Advice(errors.New("x")); got != "" {
		t.Error(got)
	}
}
