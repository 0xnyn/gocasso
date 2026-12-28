package overlaytest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
)

// Case returns a golden case by name.
func Case(name string) (*paritytest.Case, error) {
	cases, err := paritytest.Cases()
	if err != nil {
		return nil, err
	}
	for _, c := range cases {
		if c.Name == name {
			return c, nil
		}
	}
	return nil, fmt.Errorf("no golden case %s", name)
}

// Decode reads a file that holds a JSON object.
func Decode(data []byte) (*graph.Dict, error) {
	v, err := graph.DecodeJSON(data)
	if err != nil {
		return nil, err
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		return nil, fmt.Errorf("not a JSON object")
	}
	return d, nil
}

// Base makes the state before enrichment as a fresh run does: from a plan file,
// with Terraform's graph and the parsed source of a golden case.
func Base(golden, planFile string) (*enrich.State, error) {
	c, err := Case(golden)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Clean(planFile))
	if err != nil {
		return nil, err
	}
	plan, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", planFile, err)
	}
	if data, err = c.File("tfgraph.json"); err != nil {
		return nil, err
	}
	tfgraph, err := Decode(data)
	if err != nil {
		return nil, err
	}
	dump, err := c.Dump()
	if err != nil {
		return nil, err
	}
	st, err := build.New(build.Input{Plan: plan, Graph: tfgraph, CodePath: dump.Get("codepath")})
	if err != nil {
		return nil, err
	}
	st.PlannedResources = overlay.DrawableChanges(plan)
	if err := build.MakeGraph(st); err != nil {
		return nil, err
	}
	source := &graph.Dict{}
	for _, key := range []string{
		"module_source_dict", "all_module", "all_resource", "all_data", "all_provider", "all_variable", "all_locals",
		"all_output", "varfile_list",
	} {
		if v, ok := dump.Lookup(key); ok {
			source.Set(key, v)
		}
	}
	if err := build.AddSource(st, source); err != nil {
		return nil, err
	}
	return st, st.DetectProvider()
}

// Finished is [Base] after all enrichment steps.
func Finished(ctx context.Context, golden, planFile string) (*enrich.State, error) {
	st, err := Base(golden, planFile)
	if err != nil {
		return nil, err
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		return nil, err
	}
	return st, pipeline.Run(ctx, st, env)
}
