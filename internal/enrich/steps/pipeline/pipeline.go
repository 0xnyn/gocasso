// Package pipeline puts the enrichment steps together. It is the one place that
// names all eighteen, in the reference's order, with the functions that
// implement them; package enrich cannot, as the step packages import it.
//
//	st, err := enrich.FromReplay(dump) // or a state built from a plan
//	err = st.DetectProvider()
//	env, err := enrich.NewEnv(st)
//	env.Options.Replay = true
//	err = pipeline.Run(ctx, st, env)
//	out := pipeline.Export(st) // what "terravision graphdata" writes
//
// Allowed imports from this module: enrich and the step packages below it.
package pipeline

import (
	"context"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/agents"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/expand"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	awshandlers "github.com/0xnyn/gocasso/internal/enrich/steps/handlers/aws"
	azurehandlers "github.com/0xnyn/gocasso/internal/enrich/steps/handlers/azure"
	gcphandlers "github.com/0xnyn/gocasso/internal/enrich/steps/handlers/gcp"
	"github.com/0xnyn/gocasso/internal/enrich/steps/interp"
	"github.com/0xnyn/gocasso/internal/enrich/steps/relations"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/enrich/steps/typedrefs"
)

// Handlers returns a registry with the functions of every provider.
func Handlers() handlers.Registry {
	reg := handlers.NewRegistry()
	awshandlers.Register(reg)
	azurehandlers.Register(reg)
	gcphandlers.Register(reg)
	return reg
}

// Steps returns the steps of the reference's _enrich_graph_data in order.
func Steps() []enrich.StepInfo {
	specialCases, specialResources, matchResources := handlers.NewSteps(Handlers())
	steps := []enrich.StepInfo{
		{Module: "interpreter", Name: "prefix_module_names", Run: inTurn(enrich.HideTildes, typedrefs.Collect, typedrefs.Routes, interp.PrefixModuleNames)},
		{Module: "interpreter", Name: "resolve_all_variables", Run: interp.ResolveAllVariables},
		{Module: "resource_handlers", Name: "handle_special_cases", Run: specialCases},
		{Module: "graphmaker", Name: "inject_data_source_nodes", Run: relations.InjectDataSourceNodes},
		{Module: "graphmaker", Name: "add_relations", Run: relations.AddRelations},
		{Module: "agentcore_project", Name: "inject_agentcore_project", Run: annot.InjectAgentcoreProject},
		{Module: "graphmaker", Name: "consolidate_nodes", Run: shaping.ConsolidateNodes},
		{Module: "annotations", Name: "add_annotations", Run: annot.AddAnnotations},
		{Module: "graphmaker", Name: "detect_and_set_counts", Run: expand.DetectAndSetCounts},
		{Module: "graphmaker", Name: "handle_special_resources", Run: specialResources},
		{Module: "graphmaker", Name: "handle_variants", Run: shaping.HandleVariants},
		{Module: "graphmaker", Name: "create_multiple_resources", Run: expand.CreateMultipleResources},
		{Module: "graphmaker", Name: "cleanup_cross_subnet_connections", Run: expand.CleanupCrossSubnetConnections},
		{Module: "graphmaker", Name: "reverse_relations", Run: relations.ReverseRelations},
		{Module: "helpers", Name: "find_bidirectional_links", Run: relations.FindBidirectionalLinks},
		{Module: "resource_handlers", Name: "match_resources", Run: inTurn(matchResources, relations.ProtectPlaced, relations.DrawDependencies, agents.Draw)},
		{Module: "graphmaker", Name: "group_repeated_types", Run: shaping.GroupRepeatedTypes},
		{Module: "graphmaker", Name: "place_annotation_groups", Run: inTurn(shaping.PlaceAnnotationGroups, annot.DisconnectDrawn)},
	}
	for i := range steps {
		steps[i].Number = i + 1
	}
	return steps
}

// inTurn joins the port of a step with corrections before or after it, which do
// nothing unless they are switched on.
func inTurn(steps ...enrich.Step) enrich.Step {
	return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
		for _, step := range steps {
			if err := step(ctx, st, env); err != nil {
				return err
			}
		}
		return nil
	}
}

// Run runs all steps and [Finish]. An error names the step it comes from; the
// state is undefined after one. The time limit of the reference
// (TV_TIMEOUT_MINUTES) is up to the caller, as a deadline of ctx.
func Run(ctx context.Context, st *enrich.State, env enrich.Env) error {
	for _, step := range Steps() {
		if err := step.Apply(ctx, st, env); err != nil {
			return err
		}
	}
	Finish(st)
	return nil
}

// Finish is [enrich.Finish], which [Run] calls after the last step.
func Finish(st *enrich.State) { enrich.Finish(st) }

// Export is [enrich.Export]: the bytes that the graphdata command writes.
func Export(st *enrich.State) []byte { return enrich.Export(st) }
