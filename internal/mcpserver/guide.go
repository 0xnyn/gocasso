package mcpserver

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/assets/skill"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
)

type guideArgs struct {
	Provider string `json:"provider"`
	Pattern  string `json:"pattern"`
	Example  string `json:"example"`
}

// entry describes an example graph in an index.json of the skill.
type entry struct {
	Name        string `json:"name"`
	Provider    string `json:"provider,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description"`
}

// guide is the whole of diagram_guide: what a model needs to write a good graph.
type guide struct {
	Provider  string   `json:"provider"`
	Setup     setup    `json:"setup"`
	Rules     string   `json:"rules"`
	Examples  graphs   `json:"examples"`
	NodeTypes []string `json:"node_types"`
	Gallery   []entry  `json:"gallery"`
	Patterns  []entry  `json:"patterns"`
	NextStep  string   `json:"next_step"`
}

// graphs maps names to graphs, the best example first.
type graphs struct{ *graph.Dict }

// MarshalJSON writes an object with the graphs in order.
func (g graphs) MarshalJSON() ([]byte, error) {
	return graph.EncodeJSON(g.Dict, graph.JSONFormat{Compact: true, Unicode: true}), nil
}

type patternResult struct {
	Provider    string          `json:"provider"`
	Pattern     string          `json:"pattern"`
	Description string          `json:"description"`
	Graph       json.RawMessage `json:"graph"`
}

type exampleResult struct {
	Provider        string          `json:"provider"`
	Example         string          `json:"example"`
	Description     string          `json:"description"`
	Graph           json.RawMessage `json:"graph"`
	RenderGraphArgs json.RawMessage `json:"render_graph_args"`
	NextStep        string          `json:"next_step"`
}

// setup says which programs are there. Drawing a graph needs none, unlike in
// TerraVision.
type setup struct {
	Git               string   `json:"git"`
	Terraform         string   `json:"terraform"`
	ReadyForGraphs    bool     `json:"ready_for_graphs"`
	ReadyForTerraform bool     `json:"ready_for_terraform"`
	Install           []string `json:"install,omitempty"`
}

// providerGuide is what differs between the clouds in the guide.
type providerGuide struct {
	label    string // of its items in graph-format.md
	examples []string
	zones    string
}

func guideFor(provider string) (providerGuide, bool) {
	switch provider {
	case "aws":
		return providerGuide{
			"AWS",
			[]string{"three-tier-web", "aws-event-driven"},
			"AWS subnets are zonal: in a multi-AZ design, give every resource that spans zones (load balancer, NAT gateway, " +
				"compute tier, Multi-AZ database) one numbered copy in each zone's subnet.",
		}, true
	case "azure":
		return providerGuide{
			"Azure",
			[]string{"azure-three-tier", "azure-web-app"},
			"Azure subnets span zones: draw zone-redundant services once in their subnet, and put per-zone instances in " +
				"tv_azurerm_zone boxes inside it.",
		}, true
	case "gcp":
		return providerGuide{
			"GCP",
			[]string{"gcp-three-tier", "gcp-serverless-api"},
			"GCP subnets are regional: draw regional services (load balancers, managed instance groups, Cloud NAT) once, and " +
				"put per-zone instances in tv_gcp_zone boxes inside the subnet.",
		}, true
	}
	return providerGuide{}, false
}

func (s *Server) guide(a guideArgs) (any, error) {
	provider := strings.ToLower(strings.TrimSpace(a.Provider))
	p, ok := guideFor(provider)
	if !ok {
		return nil, fmt.Errorf("Unknown provider '%s'. Use one of: aws, azure, gcp.", a.Provider) //nolint:staticcheck,revive // TerraVision's text
	}
	gallery, err := index("gallery", provider)
	if err != nil {
		return nil, err
	}
	patterns, err := index("patterns", provider)
	if err != nil {
		return nil, err
	}
	switch {
	case a.Example != "":
		return example(provider, a.Example, gallery)
	case a.Pattern != "":
		e, err := find(provider, "pattern", a.Pattern, patterns)
		if err != nil {
			return nil, err
		}
		g, err := graphFile("patterns", e.Name)
		return patternResult{Provider: provider, Pattern: e.Name, Description: e.Description, Graph: g}, err
	}

	page, err := skill.Read("references/graph-format.md")
	if err != nil {
		return nil, err
	}
	types, err := nodeTypes(provider)
	if err != nil {
		return nil, err
	}
	out := guide{
		Provider: provider, Setup: s.setup(), Rules: rulesFor(string(page), p.label), Examples: graphs{&graph.Dict{}}, NodeTypes: types,
		Gallery: gallery, Patterns: patterns,
		NextStep: "Start from the closest example, keep its structure (zones, public and private subnets, internet path, shared " +
			"services), use the most specific node types, then call render_graph with a title. If a gallery design below is close " +
			"to the request, fetch it with diagram_guide(provider, example=<name>) and start from it instead: it comes with CIDR " +
			"ranges, arrow labels and flows. If a pattern matches the services asked for, fetch it with " +
			"diagram_guide(provider, pattern=<name>) and follow it too. " + p.zones + " Before rendering, check the graph against " +
			"the request: every service asked for is there with its specific type, each zone has its copies, and every node sits " +
			"in the container you meant.",
	}
	for _, name := range p.examples {
		g, err := readGraph("gallery", name)
		if err != nil {
			return nil, err
		}
		out.Examples.Set(name, g)
	}
	return out, nil
}

// index lists the graphs of one folder for a provider.
func index(folder, provider string) ([]entry, error) {
	data, err := skill.Read("examples/" + folder + "/index.json")
	if err != nil {
		return nil, err
	}
	var all, out []entry
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("the list of %s: %w", folder, err)
	}
	for _, e := range all {
		if e.Provider == provider {
			e.Provider = "" // the reply says it once
			out = append(out, e)
		}
	}
	return out, nil
}

func find(provider, kind, name string, entries []entry) (entry, error) {
	var names []string
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
		names = append(names, e.Name)
	}
	return entry{}, fmt.Errorf("Unknown %s %s '%s'. Available: %s.", provider, kind, name, strings.Join(names, ", ")) //nolint:staticcheck,revive // TerraVision's text
}

func readGraph(folder, name string) (graph.Value, error) {
	data, err := skill.Read("examples/" + folder + "/" + name + graphEnding)
	if err != nil {
		return nil, err
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return v, nil
}

// graphFile returns an example graph on one line.
func graphFile(folder, name string) (json.RawMessage, error) {
	v, err := readGraph(folder, name)
	if err != nil {
		return nil, err
	}
	return graph.EncodeJSON(v, graph.JSONFormat{Compact: true, Unicode: true}), nil
}

// example returns a design with its annotations as arguments of render_graph.
func example(provider, name string, gallery []entry) (any, error) {
	e, err := find(provider, "gallery example", name, gallery)
	if err != nil {
		return nil, err
	}
	g, err := graphFile("gallery", name)
	if err != nil {
		return nil, err
	}
	data, err := skill.Read("examples/gallery/" + name + annotationsEnding)
	if err != nil {
		return nil, err
	}
	v, err := annot.DecodeYAML(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	annotations, ok := v.(*graph.Dict)
	if !ok {
		return nil, fmt.Errorf("%s: the annotations are no mapping", name)
	}
	return exampleResult{
		Provider: provider, Example: name, Description: e.Description, Graph: g,
		RenderGraphArgs: graph.EncodeJSON(renderArgs(annotations), graph.JSONFormat{Compact: true, Unicode: true}),
		NextStep: "Adapt this design to the request: rename, add and remove services, keep its zones, subnets, endpoints and " +
			"shared services. Adapt render_graph_args the same way (every node they name must stay in the graph) and pass them to " +
			"render_graph with the graph.",
	}, nil
}

// renderArgs turns an annotation file into arguments of render_graph.
func renderArgs(annotations *graph.Dict) *graph.Dict {
	args := &graph.Dict{}
	args.Set("title", annotations.Get("title"))
	if update := annotations.GetDict("update"); update.Len() > 0 {
		args.Set("attributes", update)
	}
	labels := &graph.Dict{}
	for from, v := range annotations.GetDict("connect").All() {
		if l, ok := v.(*graph.List); ok {
			for _, item := range l.Items {
				if d, ok := item.(*graph.Dict); ok {
					for to, label := range d.All() {
						labels.Set(from+" -> "+to, label)
					}
				}
			}
		}
	}
	if labels.Len() > 0 {
		args.Set("edge_labels", labels)
	}
	if flows := annotations.GetDict("flows"); flows.Len() > 0 {
		args.Set("flows", flows)
	}
	return args
}

// cloudItem matches a list item that is about one cloud only.
var cloudItem = regexp.MustCompile(`^\s*- (AWS|Azure|GCP): `)

// skipSection marks a section that is for readers of the page, not for a model
// that has the tools.
const skipSection = "<!-- guide: skip -->"

// rulesFor shortens the page about the graph format to what matters for one
// cloud.
func rulesFor(page, label string) string {
	var out []string
	for _, section := range strings.Split(page, "\n## ") {
		if strings.Contains(section, skipSection) {
			continue
		}
		var lines []string
		for _, line := range strings.Split(section, "\n") {
			if m := cloudItem.FindStringSubmatch(line); m == nil || m[1] == label {
				lines = append(lines, line)
			}
		}
		out = append(out, strings.TrimRight(strings.Join(lines, "\n"), "\n"))
	}
	return strings.Join(out, "\n\n## ") + "\n"
}

var quotedType = regexp.MustCompile("`([a-z][a-z0-9_]*)`")

// nodeTypes lists the types of a provider, from the page that is generated for
// the skill, without old names.
func nodeTypes(provider string) ([]string, error) {
	page, err := skill.Read("references/node-types.md")
	if err != nil {
		return nil, err
	}
	current, _, _ := strings.Cut(string(page), "## Renamed types")
	var types []string
	for _, m := range quotedType.FindAllStringSubmatch(current, -1) {
		if graph.ProviderForNode(graph.InternalName(m[1]+".x")) == graph.Provider(provider) {
			types = append(types, m[1])
		}
	}
	slices.Sort(types)
	return slices.Compact(types), nil
}

func (s *Server) setup() setup {
	found := func(program string) bool {
		_, err := s.lookPath(program)
		return err == nil
	}
	out := setup{Git: "ok", ReadyForGraphs: true}
	if !found("git") {
		out.Git = "not found: only needed for a Git URL as the source"
		out.Install = append(out.Install, "Git: https://git-scm.com/downloads")
	}
	for _, engine := range []string{"terraform", "tofu"} {
		if found(engine) {
			out.Terraform, out.ReadyForTerraform = "ok ("+engine+")", true
			return out
		}
	}
	out.Terraform = "not found: only needed for drawing from Terraform code"
	out.Install = append(out.Install,
		"Terraform: https://developer.hashicorp.com/terraform/install or OpenTofu: https://opentofu.org/docs/intro/install/")
	return out
}
