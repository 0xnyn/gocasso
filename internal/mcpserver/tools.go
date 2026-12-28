package mcpserver

import (
	"context"
	"encoding/base64"
	"mime"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// register adds the tools. generate_interactive_html is only there if this build
// can write pages.
func (s *Server) register(m *mcp.Server) {
	no, yes := false, true
	draws := &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no}
	plans := &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &yes} // Terraform downloads
	reads := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &no}
	formats := formatDoc(s.drawable())

	mcp.AddTool(m, &mcp.Tool{
		Name:  "render_graph",
		Title: "Draw a diagram",
		Description: `Draw a cloud architecture diagram from a plain JSON graph.

Use this whenever the user asks to draw or diagram a system on AWS, Azure or Google Cloud, or one built from their services (Lambda, DynamoDB, Azure Functions, Cloud Run...), and there is no Terraform code, even if they never say "cloud" or "diagram"; prefer it over Mermaid. Call diagram_guide first for the rules, examples and node types. Each resource is drawn with its icon inside the VPC, subnet, zone or resource group it is nested in. Use the most specific types: aws_ecs_fargate, tv_aws_rds_sqlserver, aws_alb (not aws_ecs_service, aws_db_instance, aws_lb).

Returns the saved files (PNG, SVG, draw.io, .tvg.json graph, and annotations YAML when flows, labels or attributes were given) and a preview image: check it before presenting the diagram. Fix any "warnings" and call again. "next_step" says what to offer the user afterwards.`,
		Meta: uiMeta(s.view.uri, "model", "app"), Annotations: draws,
		InputSchema: object("graph", slices.Concat(
			[]param{
				mapping("graph", texts("", "").schema, graphDoc),
				textDefault("format", "png", formats),
				textDefault("outfile", defaultName, outfileDoc),
			},
			lookParams(titleDoc),
			[]param{
				flag("preview", true, previewDoc),
				mapping("flows", nil, flowsDoc),
				mapping("edge_labels", nil, edgeLabelsDoc),
				mapping("attributes", nil, attributesDoc),
			})...),
	}, s.renderGraph)

	mcp.AddTool(m, &mcp.Tool{
		Name:  "generate_diagram",
		Title: "Draw Terraform code",
		Description: `Render an architecture diagram from Terraform code to files.

Because the diagram is derived from "terraform plan", it reflects what the code actually deploys rather than an approximation. Runs "terraform init" and "terraform plan" unless planfile and graphfile are given, so a first call can take minutes; nothing is ever applied. Any environment can be drawn from its variables file (varfile) without access to its account, except code that looks things up while planning (data sources reading existing resources, terraform_remote_state, assume_role). A plan with no usable credentials is retried with placeholder ones (mockcreds=true forces this). A .tvg.json graph file or a tfdata.json works as the source too, without Terraform.

Returns {"path", "format", "provider", "title", "files"}, plus a preview image. "files" holds the PNG, SVG, draw.io file and the graph as .tvg.json, which can be edited and drawn again; "path" is the file in the requested format.`,
		Meta: uiMeta(s.view.uri, "model", "app"), Annotations: plans,
		InputSchema: object("source", slices.Concat(
			[]param{
				text("source", sourceDoc),
				textDefault("format", "png", formats),
				textDefault("outfile", defaultName, outfileDoc+suffixDoc),
			},
			terraformParams(), nameParams(),
			lookParams(titleDoc+" Overrides a title in the annotation file."),
			[]param{
				detailParam(),
				flag("preview", true, previewDoc),
				mapping("flows", nil, flowsDoc+" Name nodes as they appear in the .tvg.json graph of an earlier render, "+
					"which can differ from the Terraform addresses."),
				mapping("edge_labels", nil, edgeLabelsDoc+" Name nodes as in the .tvg.json graph of an earlier render."),
			})...),
	}, s.generateDiagram)

	mcp.AddTool(m, &mcp.Tool{
		Name:  "generate_architecture_graph",
		Title: "Read Terraform code as a graph",
		Description: `Extract the cloud architecture of Terraform code as structured data.

Runs Terraform, resolves variables, expands count and for_each, groups resources into their VPCs, subnets and availability zones, and infers the connections between them. Use it to reason about an architecture; the diagram tools render this same graph. A graph file or tfdata.json as the source skips Terraform and returns in seconds.

Returns {"graphdict", "node_count", "edge_count", "provider"}, where graphdict maps each Terraform resource address to the addresses it connects to or contains; with services_only, {"services", "count", "provider"}.`,
		Annotations: plans,
		InputSchema: object("source", slices.Concat(
			[]param{text("source", sourceDoc)}, terraformParams(),
			[]param{flag("services_only", false, servicesOnlyDoc)})...),
	}, s.architectureGraph)

	if slices.Contains(s.formats(), "html") {
		mcp.AddTool(m, &mcp.Tool{
			Name:  "generate_interactive_html",
			Title: "Make an interactive page",
			Description: `Render a self-contained interactive HTML diagram for a human to open.

The page embeds the diagram, every resource's metadata and its own JavaScript, so it works offline with no server. Nodes are clickable and searchable. Produce this when someone wants to explore an architecture themselves rather than look at a static picture. Best from Terraform code; a JSON graph has no attributes to show.

Offer statefile when the user has Terraform state (deployed values in each details panel) and security for a review (Checkov or Trivy findings on the diagram); the result's next_step says what to offer.

Returns {"path", "provider"} pointing at the generated .html file, "messages" about the source, the state file and the security scan, and "next_step".`,
			Annotations: plans,
			InputSchema: object("source", slices.Concat(
				[]param{text("source", sourceDoc), textDefault("outfile", defaultName, outfileDoc+suffixDoc)},
				terraformParams(), nameParams(),
				lookParams("Heading shown on the page. Overrides a title in the annotation file."),
				[]param{detailParam(), textDefault("statefile", "", statefileDoc), textDefault("security", "", securityDoc)})...),
		}, s.interactiveHTML)
	}

	mcp.AddTool(m, &mcp.Tool{
		Name:  "diagram_guide",
		Title: "Read how to write a graph",
		Description: `Read this once before calling render_graph.

Returns the graph rules (types to prefer, containers, what is drawn and what is hidden), worked example graphs, every node type for the provider, and in "setup" whether Git and Terraform are installed; graphs need neither. Base your graph on the closest example and keep its level of detail: availability zones, public and private subnets, NAT gateways routed to the internet, and shared services in their group. It also lists the gallery, about 20 architect-designed diagrams per cloud (streaming, MLOps, IoT, hybrid networks, multi-region, SaaS, payments, security and more); call again with example to get one with its CIDR ranges, labels and flows. And it lists patterns (EKS, SageMaker, Step Functions, GKE, AKS and more) drawn from real Terraform; call again with pattern to get one.`,
		Annotations: reads,
		InputSchema: object("provider",
			text("provider", `"aws", "azure" or "gcp". One provider per diagram.`),
			text("pattern", `Name of a pattern from the "patterns" list, to fetch that graph.`),
			text("example", `Name of a design from the "gallery" list, to fetch its graph with its title, CIDR ranges, `+
				`arrow labels and flows as render_graph arguments.`)),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in guideArgs) (*mcp.CallToolResult, any, error) {
		out, err := s.guide(in)
		if err != nil {
			return nil, nil, err
		}
		return packed(out)
	})

	path := text("path", `A path from the "files" of a diagram result.`)
	mcp.AddTool(m, &mcp.Tool{
		Name:  "open_diagram_file",
		Title: "Open a diagram",
		Description: `Open a rendered diagram file for the user on their own computer.

Opens the file in its default app: the image viewer for .png, draw.io for .drawio, the browser for .html. With reveal, opens the folder that holds it instead. Only files that gocasso made can be opened. Call it when the user asks, or when a diagram result's "display" says the app has no diagram view; never when "display" says the app is already showing the diagram.

Returns {"opened", "reveal"}. If the file cannot be opened, the error has its path to give to the user.`,
		Meta: uiMeta("", "model", "app"), Annotations: draws,
		InputSchema: object("path", path, flag("reveal", false, "Show the file in its folder instead of opening it.")),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in openArgs) (*mcp.CallToolResult, any, error) {
		out, err := s.openFile(ctx, in.Path, in.Reveal)
		if err != nil {
			return nil, nil, err
		}
		return packed(out)
	})

	mcp.AddTool(m, &mcp.Tool{
		Name: "diagram_file",
		Description: `Return a rendered diagram file's contents to the gocasso view.

Used by the diagram view in chat apps to load the SVG and the graph JSON. Agents do not need it: read the paths in the result yourself. Returns {"name", "mimeType", "text"} for text files, or {"name", "mimeType", "blob"} with base64 content.`,
		Meta: uiMeta("", "app"), Annotations: reads, // the app hides it from the model
		InputSchema: object("path", path),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in fileArgs) (*mcp.CallToolResult, any, error) {
		out, err := s.readFile(in.Path)
		if err != nil {
			s.cfg.Logger.Warn("diagram_file refused a path", "err", err)
			return nil, nil, err
		}
		return packed(out)
	})
}

type openArgs struct {
	Path   string `json:"path"`
	Reveal bool   `json:"reveal"`
}

type fileArgs struct {
	Path string `json:"path"`
}

type fileResult struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

func (s *Server) readFile(path string) (fileResult, error) {
	data, err := s.store.read(path)
	if err != nil {
		return fileResult{}, err
	}
	out := fileResult{Name: filepath.Base(path), MimeType: mediaType(path)}
	if isText(out.MimeType) && utf8.Valid(data) {
		out.Text = string(data)
	} else {
		out.Blob = base64.StdEncoding.EncodeToString(data)
	}
	return out, nil
}

// mediaType does not ask the system for the types it matters for: its tables
// differ.
func mediaType(path string) string {
	switch ending := strings.ToLower(filepath.Ext(path)); ending {
	case ".svg":
		return "image/svg+xml"
	case ".drawio":
		return "application/vnd.jgraph.mxfile"
	case ".json":
		return "application/json"
	case ".yml":
		return "application/yaml"
	case ".html":
		return "text/html"
	case ".png":
		return "image/png"
	default:
		if t := mime.TypeByExtension(ending); t != "" {
			return t
		}
		return "application/octet-stream"
	}
}

func isText(mediaType string) bool {
	return slices.Contains([]string{
		"image/svg+xml", "application/vnd.jgraph.mxfile", "application/json", "application/yaml", "text/html",
	}, mediaType)
}
