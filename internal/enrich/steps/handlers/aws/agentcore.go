package awshandlers

import (
	"regexp"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

const agentCoreTarget = "aws_bedrockagentcore_gateway_target"

// planOrSource returns the plan's metadata, or the source's if there is none.
func planOrSource(st *enrich.State) *graph.Dict {
	if st.OriginalMeta.Len() > 0 {
		return st.OriginalMeta
	}
	return st.Meta
}

var lambdaARN = regexp.MustCompile(`arn:aws[a-z-]*:lambda:[^:]+:[^:]+:function:([A-Za-z0-9_-]+)`)

// handleAgentCoreGatewayTargets is aws_handle_agentcore_gateway_targets: a
// gateway target without a link to a function gets one from the function whose
// name is in an ARN among its attributes.
func handleAgentCoreGatewayTargets(st *enrich.State, _ enrich.Env) {
	const lambda = "aws_lambda_function"
	metadata := planOrSource(st)
	functions := map[string]string{}
	for node := range st.Graph.All() {
		if graph.TypeOf(node) == lambda {
			if name, ok := metadata.GetDict(node).GetStr("function_name"); ok {
				functions[name] = node
			}
		}
	}
	for target, links := range st.Graph.All() {
		if graph.TypeOf(target) != agentCoreTarget {
			continue
		}
		linked := false
		for _, link := range links.All() {
			linked = linked || graph.TypeOf(link) == lambda
		}
		for node, others := range st.Graph.All() {
			linked = linked || graph.TypeOf(node) == lambda && others.Contains(target)
		}
		if linked {
			continue
		}
		text := ""
		if v, ok := metadata.Lookup(target); ok {
			text = graph.PyStr(v)
		}
		for _, m := range lambdaARN.FindAllStringSubmatch(text, -1) {
			if function := functions[m[1]]; function != "" {
				st.Graph.Get(function).AppendNew(target)
			}
		}
	}
}

// handleAgentCoreLabels is aws_handle_agentcore_labels: gateways and runtimes
// that speak MCP or A2A say so in their label, and a target's MCP server outside
// AWS becomes a node.
func handleAgentCoreLabels(st *enrich.State, env enrich.Env) {
	err := annot.EnrichAgentcore(st, func(node string) string { return cardLabel(st, env, node) })
	if err != nil {
		handlers.Raise("%v", err)
	}
}
