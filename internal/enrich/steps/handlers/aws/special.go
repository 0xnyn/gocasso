package awshandlers

import (
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// handleSpecialCases is step 3 for AWS. The disconnect list is empty for AWS, so
// only the first line does anything.
func handleSpecialCases(st *enrich.State, env enrich.Env) {
	st.Graph = linkSQSQueuePolicy(st)
	for _, node := range sorted(st.Graph.Keys()) {
		for _, d := range env.Rules.Tables.DisconnectList {
			if strings.Contains(node, d) {
				st.Graph.SetLinks(node)
			}
		}
	}
}

// linkSQSQueuePolicy links whatever points at a queue's policy to the queue. The
// result is a new graph with the same lists.
//
// Upstream quirk (KW-134): "aws_sqs_queue" is also part of the type of the policy, and of
// any policy that points at another one.
func linkSQSQueuePolicy(st *enrich.State) *graph.Graph {
	g := st.Graph
	result := g.CloneShallow()
	policyToQueue := map[string]string{}
	nodes := sorted(g.Keys())
	for _, node := range nodes {
		if !strings.Contains(node, "aws_sqs_queue") {
			continue
		}
		for _, link := range g.Get(node).All() {
			if strings.Contains(link, "aws_sqs_queue_policy") {
				if st.Corrects(enrich.KW134) && (graph.TypeOf(node) != "aws_sqs_queue" || graph.TypeOf(link) != "aws_sqs_queue_policy") {
					st.MarkCorrected(enrich.KW134)
					continue
				}
				policyToQueue[link] = node
			}
		}
	}
	for _, node := range nodes {
		// The list may grow while it is read; what is added is read as well
		for _, link := range g.Get(node).All() {
			queue, ok := policyToQueue[link]
			if ok && strings.Contains(link, "aws_sqs_queue_policy.") && queue != node {
				result.Get(node).AppendNew(queue)
			}
		}
	}
	return result
}
