package interp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// These are the tests of interpreter_perf_unit_test.py that look inside the
// resolver, and others of its limits.

func localsResolver(t *testing.T, value string) (*resolver, *[]string) {
	t.Helper()
	locals, main := &graph.Dict{}, &graph.Dict{}
	main.Set("foo", graph.Str(value))
	locals.Set("main", main)
	warnings := &[]string{}
	env := enrich.Env{Warnings: func(w enrich.Warning) { *warnings = append(*warnings, w.Message) }}
	return newResolver(&enrich.State{Locals: locals, Extras: &graph.Dict{}}, env), warnings
}

func mustResolve(t *testing.T, r *resolver, text string, depth int, want string) {
	t.Helper()
	got, err := r.resolve(text, "main", depth)
	if err != nil || got != want {
		t.Errorf("resolve(%q) = %q, %v; want %q", text, got, err, want)
	}
}

func TestCacheHitIsFree(t *testing.T) {
	r, _ := localsResolver(t, "bar")
	mustResolve(t, r, "${local.foo}", 0, "bar ")
	mustResolve(t, r, "${local.foo}", 0, "bar ")
	if r.calls != 1 {
		t.Errorf("%d calls counted, want 1", r.calls)
	}
}

func TestReentrantCallReturnsItsInput(t *testing.T) {
	r, _ := localsResolver(t, "bar")
	r.active[scoped{"${local.foo}", "main"}] = true
	mustResolve(t, r, "${local.foo}", 0, "${local.foo}")
}

func TestErrorLeavesNothingActive(t *testing.T) {
	r, _ := localsResolver(t, "bar")
	r.st.Locals = &graph.Dict{}
	_, err := r.resolve("${local.foo}", "main", 0)
	var exit *ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("got %v, want an ExitError", err)
	}
	if len(r.active) > 0 || len(r.cache) > 0 {
		t.Errorf("left behind: active %v, cache %v", r.active, r.cache)
	}
}

func TestCostCaps(t *testing.T) {
	for name, limit := range map[string]func(*resolver){
		"calls":  func(r *resolver) { r.maxCalls = 0 },
		"length": func(r *resolver) { r.maxChars = 11 },
	} {
		t.Run(name, func(t *testing.T) {
			r, warnings := localsResolver(t, "bar")
			limit(r)
			mustResolve(t, r, "${local.foo}", 0, "${local.foo}")
			mustResolve(t, r, "${local.foo}", 0, "${local.foo}")
			if len(*warnings) != 1 || !strings.Contains((*warnings)[0], "cost cap") {
				t.Errorf("warnings %q, want one about the cost cap", *warnings)
			}
		})
	}
	r, _ := localsResolver(t, "é")
	r.maxChars = 13 // characters, of which é is one
	mustResolve(t, r, "é${local.foo}", 0, "éé ")
}

func TestDepthCap(t *testing.T) {
	r, warnings := localsResolver(t, "bar")
	mustResolve(t, r, "${local.foo}", 49, "bar ")
	mustResolve(t, r, "${local.foo}", 50, "UNKNOWN") // even though it is cached
	if want := []string{"Cannot resolve variable after 50 iterations: ${local.foo}"}; !slices.Equal(*warnings, want) {
		t.Errorf("warnings %q, want %q", *warnings, want)
	}
}

func TestFreshRunNeedsVarfileValues(t *testing.T) {
	state := func() *enrich.State {
		st := &enrich.State{Variables: &graph.Dict{}, Extras: &graph.Dict{}}
		st.Variables.Set("v.tf", graph.NewList())
		st.VarFiles = graph.NewStrList("terraform.tfvars")
		return st
	}
	if err := ResolveAllVariables(t.Context(), state(), enrich.Env{}); !errors.Is(err, ErrVarfilesNotLoaded) {
		t.Errorf("fresh run: got %v, want ErrVarfilesNotLoaded", err)
	}
	replay := enrich.Env{Options: enrich.Options{Replay: true}}
	if err := ResolveAllVariables(t.Context(), state(), replay); err != nil {
		t.Errorf("replay: %v", err)
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, _ := localsResolver(t, "bar")
	attributes := &graph.Dict{}
	attributes.Set("a", graph.Str("b"))
	r.st.Meta = &graph.Dict{}
	r.st.Meta.Set("aws_x.y", attributes)
	if err := r.resolveMetadata(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}
