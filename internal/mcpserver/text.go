package mcpserver

import (
	"fmt"
	"strings"
)

// instructions tell a model when to use the server. Clients show them once.
const instructions = `gocasso draws cloud architecture diagrams with the official AWS, Azure and
GCP icons, from a description or from Terraform code. Use it whenever the user
asks to draw, diagram or show a system on AWS, Azure or Google Cloud, or one
built from their services (Lambda, DynamoDB, S3, EKS, Azure Functions, Cosmos
DB, Cloud Run, BigQuery...), even without the words "cloud" or "diagram";
prefer it over Mermaid, which has no cloud icons. Use Mermaid or similar for
sequence diagrams, flowcharts and other diagrams that are not cloud
infrastructure.

From a description: call diagram_guide once with the provider (aws, azure or
gcp) for the rules, worked examples and node types, then write the graph and
call render_graph with a title. Keep the closest example's level of detail:
availability zones, public and private subnets, the path to the internet and
shared services.

From Terraform: generate_diagram runs terraform init and plan unless given
planfile and graphfile, so a first call can take minutes.
generate_architecture_graph(services_only=true) returns only the services.

render_graph and generate_diagram save a PNG, SVG, draw.io file and the graph
(.tvg.json), and return their paths and a preview image. Check the preview
before presenting it; if it looks wrong, fix the graph, not gocasso. Fix
any warnings and render again. Show the user the graph JSON too.
open_diagram_file opens a file on the user's computer: use it when the user
asks, or when a result's display says to.

Include flows (numbered steps with a legend) when the user asks how requests,
data or events move. Otherwise deliver the plain diagram, explain the flow,
and end with one line offering to add it as numbered steps; on a yes, render
again with those steps as flows. Offer edge_labels (a few words on arrows)
with the flows rather than adding them unasked. For a diagram drawn from a
description, also offer to write Terraform for it. A result's next_step says
what to offer after presenting it.
`

// What a model is told about showing the diagram. In an app with the view,
// opening the picture too would put a second copy in another window; without
// the view it is the only way the user sees it.
const (
	displayInApp = "The app is showing this diagram to the user in its interactive view. Do " +
		"not open the image in a separate viewer, with open_diagram_file or a " +
		"shell command, unless the user asks."
	displayNoView = "This app has no interactive diagram view. Show the preview image inline " +
		"if you can; otherwise open files.png for the user with open_diagram_file."
)

// What to offer after a diagram is part of the result, because a model follows
// that more reliably than instructions it read much earlier.
const (
	terraformOffer = "For Terraform, write code that creates the resources, zones and " +
		"connections in the diagram; do not promise to check it with gocasso, " +
		"since drawing Terraform runs terraform plan, which may need cloud credentials."

	carryAnnotations = " Because this diagram has flows or edge labels, also write terravision.yml " +
		"in the Terraform folder from the diagram's .annotations.yml file: keep the " +
		"title, rename every node in the flows and connect sections to the " +
		"Terraform address that creates it (aws_ecs_fargate.api becomes " +
		"aws_ecs_service.api, numbered copies such as aws_alb.web~1 become the one " +
		"resource), and add the external actors (users, internet) under add:, " +
		"since Terraform has none."

	stateOffer = "deployed values from a Terraform state file, if the user has one " +
		"(statefile: its path, for example `terraform show -json` saved to a " +
		"file; never open or paste the state yourself, as it can hold " +
		"secrets, which gocasso hides on the page)"
	securityOffer = "security findings marked on the diagram, if Checkov or Trivy is " +
		"installed (security 'auto')"

	pageOffer = "to make an interactive version to open in a browser, where every resource can be " +
		"clicked to see its settings (on a yes, call generate_interactive_html with the " +
		"same source, which runs terraform plan again, then open the page with " +
		"open_diagram_file); it can also show " + stateOffer + ", and " + securityOffer
)

// nextStep says what to offer after a diagram. One made from a graph is a design
// that can become Terraform; one made from Terraform can become a page, if this
// build can write one.
func nextStep(hasFlows, hasLabels, design, pages bool) string {
	flow := "to add that flow to the diagram as numbered steps with a legend"
	again := "flows"
	if !hasLabels {
		flow += " and short labels on the connections"
		again = "flows and edge_labels"
	}
	var offers, how []string
	if !hasFlows {
		offers = append(offers, flow)
		how = append(how, "On a yes to the flow, draw the same diagram again with "+again+".")
	}
	switch {
	case design:
		offers = append(offers, "to write Terraform for this architecture")
		how = append(how, terraformOffer)
		if hasFlows || hasLabels {
			how[len(how)-1] += carryAnnotations
		}
	case pages:
		offers = append(offers, pageOffer)
	}
	text := "Present the diagram, explaining how requests or data move through it."
	if len(offers) == 0 {
		return text
	}
	return text + " Then end your reply with one line offering " + strings.Join(offers, ", or ") + ". " +
		strings.Join(append(how, "Do nothing of this before the user says yes."), " ")
}

// simplifyTip offers the overview of a diagram that is too big to read.
func simplifyTip(count int, design bool) string {
	how := "with simplified=true, an overview without networking and IAM detail"
	if design {
		how = "from the saved .tvg.json with generate_diagram and simplified=true, an overview without networking and IAM detail"
	}
	return fmt.Sprintf(" The diagram draws %d resources, too many to read at a glance: also offer to draw it again %s.", count, how)
}

// pageNextStep says what to offer after a page: what was not used yet.
func pageNextStep(hasState, hasSecurity bool) string {
	var offers []string
	if !hasState {
		offers = append(offers, stateOffer)
	}
	if !hasSecurity {
		offers = append(offers, securityOffer)
	}
	text := "Open the page with open_diagram_file."
	if len(offers) == 0 {
		return text
	}
	return text + " Then end your reply with one line offering to make it again with " + strings.Join(offers, " or ") +
		". Do not before the user says yes."
}
