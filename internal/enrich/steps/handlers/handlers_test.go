package handlers_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	awshandlers "github.com/0xnyn/gocasso/internal/enrich/steps/handlers/aws"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// What the operations do is tested in subpackage aws, against the reference.
// These tests are about the registry and the dispatch.

func newState(t *testing.T, provider string, nodes ...string) (*enrich.State, enrich.Env) {
	t.Helper()
	st := &enrich.State{
		Graph: graph.NewGraph(), Meta: &graph.Dict{}, NodeList: graph.NewNames(nodes...),
		ProviderDetection: &graph.Dict{}, Extras: &graph.Dict{},
	}
	for _, node := range nodes {
		st.Graph.SetLinks(node)
	}
	st.ProviderDetection.Set("primary_provider", graph.Str(provider))
	env, err := enrich.NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	return st, env
}

func nothing(context.Context, *enrich.State, enrich.Env) error { return nil }

func wantError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Errorf("error %v, want one with %q", err, text)
	}
}

// Upstream's test_handler_functions_exist.py: every function that a handler
// entry names must exist.
func TestEveryHandlerFunctionIsRegistered(t *testing.T) {
	t.Parallel()
	reg := handlers.NewRegistry()
	awshandlers.Register(reg)
	if err := reg.Validate("aws"); err != nil {
		t.Error(err)
	}
	err := reg.Validate("aws", "gcp")
	if !errors.Is(err, enrich.ErrNotImplemented) {
		t.Errorf("a provider without functions is valid: %v", err)
	}
	wantError(t, err, "the steps of gcp are not registered")
	wantError(t, err, "gcp function gcp_link_igms_to_subnet_zones: not implemented")
	wantError(t, err, "gcp function generate_zone_node_name: not implemented")
}

func TestBadRegistrationsAreReported(t *testing.T) {
	t.Parallel()
	generate := func(string, *graph.Dict) string { return "" }
	for want, register := range map[string]func(handlers.Registry){
		"aws has no function aws_handle_x upstream": func(r handlers.Registry) { r.Register("aws", "aws_handle_x", nothing) },
		"aws_handle_sg is registered twice": func(r handlers.Registry) {
			r.Register("aws", "aws_handle_sg", nothing)
			r.RegisterGenerator("aws", "aws_handle_sg", generate)
		},
		"aws function aws_handle_sg is nil":  func(r handlers.Registry) { r.Register("aws", "aws_handle_sg", nil) },
		`provider "oracle" is not supported`: func(r handlers.Registry) { r.RegisterSteps("oracle", nothing, nothing) },
		"aws: a step is nil":                 func(r handlers.Registry) { r.RegisterSteps("aws", nothing, nil) },
		"aws steps are registered twice": func(r handlers.Registry) {
			r.RegisterSteps("aws", nothing, nothing)
			r.RegisterSteps("aws", nothing, nothing)
		},
	} {
		reg := handlers.NewRegistry()
		register(reg)
		wantError(t, reg.Validate(), want)
		// The steps refuse to run too
		st, env := newState(t, "aws")
		first, second, third := handlers.NewSteps(reg)
		for _, step := range []enrich.Step{first, second, third} {
			wantError(t, step(t.Context(), st, env), want)
		}
	}
}

func TestStepsNeedAProviderWithFunctions(t *testing.T) {
	t.Parallel()
	reg := handlers.NewRegistry()
	awshandlers.Register(reg)
	first, second, third := handlers.NewSteps(reg)
	for _, step := range []enrich.Step{first, second, third} {
		st, env := newState(t, "azure", "azurerm_subnet.a")
		if err := step(t.Context(), st, env); !errors.Is(err, enrich.ErrNotImplemented) {
			t.Errorf("azure: %v", err)
		}
		st, env = newState(t, "aws")
		st.ProviderDetection = nil
		wantError(t, step(t.Context(), st, env), "provider detection has not been run")
	}
	_, step, _ := handlers.NewSteps(handlers.Registry{})
	st, env := newState(t, "aws")
	wantError(t, step(t.Context(), st, env), "not made with NewRegistry")
}

// Upstream: "before" runs the function first, anything else the operations.
func TestExecutionOrder(t *testing.T) {
	t.Parallel()
	for order, want := range map[model.HandlerOrder]bool{
		model.OrderBefore: true, model.OrderAfter: false, model.OrderDefault: false,
	} {
		saw := false
		reg := handlers.NewRegistry()
		reg.RegisterSteps("aws", nothing, nothing)
		reg.Register("aws", "aws_handle_sg", func(_ context.Context, st *enrich.State, _ enrich.Env) error {
			saw = st.Graph.Has("aws_x.y")
			return nil
		})
		st, env := newState(t, "aws", "aws_x.y")
		env.Rules.Handlers = []rules.HandlerConfig{{
			Pattern: "s_x", Order: order, Function: "aws_handle_sg",
			Transformations: []rules.Transformation{deleteNodes("aws_x")},
		}}
		_, step, _ := handlers.NewSteps(reg)
		if err := step(t.Context(), st, env); err != nil {
			t.Fatal(err)
		}
		if saw != want || st.Graph.Has("aws_x.y") {
			t.Errorf("order %q: the function saw the node: %v, want %v", order, saw, want)
		}
	}
}

func deleteNodes(pattern string) rules.Transformation {
	return rules.Transformation{
		Operation: "delete_nodes",
		Params:    []model.Param{{Name: "resource_pattern", Value: model.String(pattern)}},
	}
}

// An entry runs for the types in the plan only, even if the graph has others.
func TestEntriesRunForTypesInTheNodeList(t *testing.T) {
	t.Parallel()
	reg := handlers.NewRegistry()
	reg.RegisterSteps("aws", nothing, nothing)
	_, step, _ := handlers.NewSteps(reg)
	st, env := newState(t, "aws", "module.m.aws_a.x", "aws_b.x")
	st.NodeList = graph.NewNames("module.m.aws_a.x")
	env.Rules.Handlers = []rules.HandlerConfig{
		{Pattern: "_a", Transformations: []rules.Transformation{deleteNodes("aws_a")}},
		{Pattern: "aws_b", Transformations: []rules.Transformation{deleteNodes("aws_b")}},
	}
	if err := step(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	if got := st.Graph.Keys(); !slices.Equal(got, []string{"aws_b.x"}) {
		t.Errorf("nodes left: %v", got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := step(ctx, st, env); !errors.Is(err, context.Canceled) {
		t.Errorf("after cancelling: %v", err)
	}
	st.NodeList = nil
	wantError(t, step(t.Context(), st, env), "no node_list")
}

func TestApplyTransformationsChecksArguments(t *testing.T) {
	t.Parallel()
	reg := handlers.NewRegistry()
	awshandlers.Register(reg)
	text := func(name, value string) model.Param { return model.Param{Name: name, Value: model.String(value)} }
	insert := func(generator string) rules.Transformation {
		return rules.Transformation{Operation: "insert_intermediate_node", Params: []model.Param{
			text("parent_pattern", "aws_vpc"), text("child_pattern", "aws_subnet"), text("intermediate_node_generator", generator),
		}}
	}
	for want, transformation := range map[string]rules.Transformation{
		`unknown transformer operation: "explode"`:      {Operation: "explode"},
		`missing argument "resource_pattern"`:           {Operation: "delete_nodes"},
		`unexpected argument "pattern"`:                 {Operation: "delete_nodes", Params: []model.Param{text("pattern", "x")}},
		`argument "resource_pattern" wants str`:         {Operation: "delete_nodes", Params: []model.Param{{Name: "resource_pattern", Value: model.Int(1)}}},
		`could not resolve function "generate_nothing"`: insert("generate_nothing"),
		"generate_zone_node_name: not implemented":      insert("generate_zone_node_name"),
		"aws_handle_sg does not generate names":         insert("aws_handle_sg"),
	} {
		st, env := newState(t, "aws", "aws_vpc.v")
		err := handlers.ApplyTransformations(t.Context(), reg, []rules.Transformation{transformation}, st, env)
		wantError(t, err, want)
	}

	// Names of generators are looked up in every provider's functions
	st, env := newState(t, "gcp", "aws_subnet.s~2")
	if err := handlers.ApplyTransformations(t.Context(), reg, []rules.Transformation{insert("generate_az_node_name")}, st, env); err != nil {
		t.Fatal(err)
	}
	if !st.Graph.Get("aws_az.availability_zone_2~2").Contains("aws_subnet.s~2") {
		t.Errorf("no zone box: %v", st.Graph.Keys())
	}
}

// Where an operation calls a dict method on metadata that is not a dict, Python
// raises; so must the step, and not panic or carry on.
func TestMetadataThatIsNoDictIsAnError(t *testing.T) {
	t.Parallel()
	const vpc, subnet, other, lambda = "aws_vpc.v", "aws_subnet.s", "aws_subnet.t", "aws_lambda_function.f"
	name := func(string, *graph.Dict) string { return "aws_az.z" }
	for operation, run := range map[string]func(*enrich.State, enrich.Env){
		"insert": func(st *enrich.State, env enrich.Env) {
			handlers.InsertIntermediateNode(st, env, "aws_vpc", "aws_subnet", name, true, false, nil)
		},
		"insert with plan keys": func(st *enrich.State, env enrich.Env) {
			st.OriginalMeta = &graph.Dict{}
			plan := &graph.Dict{}
			plan.Set("region", graph.Str("eu"))
			st.OriginalMeta.Set(subnet, plan)
			handlers.InsertIntermediateNode(st, env, "aws_vpc", "aws_subnet", name, true, false, []string{"region"})
		},
		"link": func(st *enrich.State, _ enrich.Env) {
			handlers.LinkByMetadataPattern(st, "aws_subnet", "aws_x.y", "name", "x")
		},
		"expand, subnet": func(st *enrich.State, _ enrich.Env) {
			handlers.ExpandToNumberedInstances(st, "aws_lambda_function", "subnet_ids", true, true, "aws_subnet")
		},
		"expand, resource": func(st *enrich.State, _ enrich.Env) {
			handlers.ExpandToNumberedInstances(st, "aws_subnet", "subnet_ids", true, true, "aws_vpc")
		},
	} {
		for _, bad := range []graph.Value{nil, graph.Str("text"), graph.Bool(true), graph.NewList()} {
			st, env := newState(t, "aws", vpc, subnet, other, lambda)
			st.Graph.Get(vpc).Append(subnet)
			st.Meta.Set(subnet, bad)
			err := handlers.Guard(func(_ context.Context, st *enrich.State, env enrich.Env) error {
				run(st, env)
				return nil
			})(t.Context(), st, env)
			var fault *handlers.Fault
			if !errors.As(err, &fault) {
				t.Errorf("%s with %s: error %v, want a Fault", operation, graph.PyRepr(bad), err)
			}
		}
	}
}

func TestGuard(t *testing.T) {
	t.Parallel()
	st, env := newState(t, "aws")
	missing := handlers.Guard(func(_ context.Context, st *enrich.State, _ enrich.Env) error {
		handlers.Links(st, "aws_x.y")
		return nil
	})
	err := missing(t.Context(), st, env)
	var fault *handlers.Fault
	if !errors.As(err, &fault) {
		t.Errorf("not a Fault: %v", err)
	}
	wantError(t, err, `node "aws_x.y" is not in the graph`)

	defer func() {
		if recover() == nil {
			t.Error("another panic is swallowed")
		}
	}()
	_ = handlers.Guard(func(context.Context, *enrich.State, enrich.Env) error { panic("a bug") })(t.Context(), st, env)
}
