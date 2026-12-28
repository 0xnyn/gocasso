package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	goflag "flag"
	"fmt"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/0xnyn/gocasso/internal/graph"
)

var update = goflag.Bool("update", false, "rewrite testdata/mcp; review the difference") //nolint:gochecknoglobals // a flag of the tests

const replaySource = "../../testdata/golden/aws/bastion/input.tfdata.json"

// desk records what would be opened.
type desk struct {
	mu     sync.Mutex
	opened []string
	err    error
}

func (d *desk) Open(_ context.Context, file string, reveal bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.opened = append(d.opened, fmt.Sprintf("%s reveal=%t", filepath.Base(file), reveal))
	return d.err
}

// newServer makes a server whose diagrams always have the same footer.
func newServer(t *testing.T, change func(*Config)) *Server {
	t.Helper()
	cfg := Config{
		LaunchDir: t.TempDir(), OutputDir: "diagrams", IndexDir: t.TempDir(), Opener: &desk{},
		Environ: []string{"SOURCE_DATE_EPOCH=0"}, Timeout: 10 * time.Minute, // the race detector takes its time
	}
	if change != nil {
		change(&cfg)
	}
	s, err := New(cfg)
	must(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func connect(t *testing.T, s *Server, withView bool, opt *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	if opt == nil {
		opt = &mcp.ClientOptions{}
	}
	opt.Capabilities = &mcp.ClientCapabilities{}
	if withView {
		opt.Capabilities.AddExtension(uiExtension, map[string]any{"mimeTypes": []string{uiMimeType}})
	}
	there, here := mcp.NewInMemoryTransports()
	server, err := s.protocol().Connect(t.Context(), there, nil)
	must(t, err)
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, opt).Connect(t.Context(), here, nil)
	must(t, err)
	t.Cleanup(func() { _ = client.Close(); _ = server.Wait() })
	return client
}

type fields = map[string]any

func call(t *testing.T, c *mcp.ClientSession, tool string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	must(t, err)
	return res
}

func textIn(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("no content; older clients would see nothing")
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("the first block is a %T", res.Content[0])
	}
	return text.Text
}

// diagram is a result as a client sees it.
type diagram struct {
	Path, Format, Provider, Title, Display string
	Files                                  map[string]string
	Warnings                               []string
	NextStep                               string `json:"next_step"`
	GraphPath                              string `json:"graph_path"`
	NodeCount                              int    `json:"node_count"`
	EdgeCount                              int    `json:"edge_count"`
}

func decode[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	text := textIn(t, res)
	if res.IsError {
		t.Fatalf("tool error: %s", text)
	}
	var v T
	must(t, json.Unmarshal([]byte(text), &v))
	// The structured copy, which the view reads, says the same.
	var a, b any
	must(t, json.Unmarshal([]byte(text), &a))
	structured, err := json.Marshal(res.StructuredContent)
	must(t, err)
	must(t, json.Unmarshal(structured, &b))
	if fmt.Sprint(a) != fmt.Sprint(b) {
		t.Errorf("text and structured content differ:\n%v\n%v", a, b)
	}
	return v
}

func wantError(t *testing.T, res *mcp.CallToolResult, part string) {
	t.Helper()
	if text := textIn(t, res); !res.IsError || !strings.Contains(text, part) {
		t.Errorf("error=%t %q, want an error with %q", res.IsError, text, part)
	}
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	must(t, err)
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

func small() fields {
	return fields{
		"tv_aws_users.u":          []string{"aws_lambda_function.api"},
		"aws_lambda_function.api": []string{"aws_dynamodb_table.t"},
	}
}

func listTools(t *testing.T, s *Server) []*mcp.Tool {
	t.Helper()
	list, err := connect(t, s, true, nil).ListTools(t.Context(), nil)
	must(t, err)
	return list.Tools
}

// ── What the server says about itself ──

func TestInitialize(t *testing.T) {
	t.Parallel()
	for _, withView := range []bool{true, false} {
		init := connect(t, newServer(t, nil), withView, nil).InitializeResult()
		if _, ok := init.Capabilities.Extensions[uiExtension]; !ok {
			t.Error("the view extension is not announced")
		}
		if init.ServerInfo.Name != "gocasso" || !strings.Contains(init.Instructions, "gocasso") {
			t.Errorf("server info = %+v", init.ServerInfo)
		}
		if init.Capabilities.Logging != nil { //nolint:staticcheck // deprecated, and we do not offer it
			t.Error("logging is announced")
		}
	}
}

// The list as recorded: names, descriptions, schemas and _meta.
func TestToolsListGolden(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	s.formats = func() []string { return []string{"svg", "png", "pdf", "drawio", "html"} }
	got, err := json.MarshalIndent(listTools(t, s), "", "  ")
	must(t, err)
	got = append(regexp.MustCompile(`diagram-[0-9a-f]{12}\.html`).ReplaceAll(got, []byte("diagram-HASH.html")), '\n')
	const file = "../../testdata/mcp/tools-list.json"
	if *update {
		must(t, os.WriteFile(file, got, 0o600))
	}
	want, err := os.ReadFile(file)
	must(t, err)
	if !bytes.Equal(got, want) {
		t.Errorf("tools/list differs from %s; run go test -run TestToolsListGolden -update and review", file)
	}
}

// test_all_tools_registered, test_tool_schema_exposes_expected_parameters,
// test_source_is_the_only_required_parameter
func TestToolParameters(t *testing.T) {
	t.Parallel()
	terraform := []string{"source", "varfile", "workspace", "planfile", "graphfile", "simplified", "annotate", "upgrade", "mockcreds", "compat", "redact", "corrections", "stack", "stack_plans", "stack_map", "group_by"}
	names := []string{"use_tf_names", "use_resource_names", "fontsize", "iconsize", "title", "outfile"}
	want := map[string][]string{ // the required one first
		"render_graph": {
			"graph", "format", "outfile", "fontsize", "iconsize", "title", "preview", "flows", "edge_labels", "attributes",
		},
		"generate_diagram":            slices.Concat(terraform, names, []string{"detail", "format", "preview", "flows", "edge_labels"}),
		"generate_architecture_graph": append(slices.Clone(terraform), "services_only"),
		"generate_interactive_html":   slices.Concat(terraform, names, []string{"detail", "statefile", "security"}),
		"diagram_guide":               {"provider", "pattern", "example"},
		"open_diagram_file":           {"path", "reveal"},
		"diagram_file":                {"path"},
	}
	tools := listTools(t, newServer(t, nil))
	if len(tools) != len(want) {
		t.Errorf("%d tools, want %d", len(tools), len(want))
	}
	for _, tool := range tools {
		schema := tool.InputSchema.(map[string]any)
		properties := schema["properties"].(map[string]any)
		expected := slices.Sorted(slices.Values(want[tool.Name]))
		if got := slices.Sorted(maps.Keys(properties)); !slices.Equal(got, expected) {
			t.Errorf("%s takes %v, want %v", tool.Name, got, expected)
		}
		if got := fmt.Sprint(schema["required"]); got != "["+want[tool.Name][0]+"]" {
			t.Errorf("%s requires %s", tool.Name, got)
		}
		// test_everything_the_model_reads_fits_client_limits: OpenAI refuses
		// descriptions of more than 1024 characters.
		if n := utf8.RuneCountInString(tool.Description); n < 50 || n > 1024 {
			t.Errorf("the description of %s has %d characters", tool.Name, n)
		}
		for name, p := range properties {
			p := p.(map[string]any)
			doc, _ := p["description"].(string)
			if n := utf8.RuneCountInString(doc); n == 0 || n > 1024 {
				t.Errorf("the description of %s.%s has %d characters", tool.Name, name, n)
			}
			// test_schemas_are_plain_json_types
			kinds := []any{"string", "integer", "boolean", "array"}
			if slices.Contains([]string{"graph", "flows", "edge_labels", "attributes"}, name) {
				kinds = []any{"object"}
			}
			if !slices.Contains(kinds, p["type"]) {
				t.Errorf("%s.%s has the type %v", tool.Name, name, p["type"])
			}
		}
	}
	if n := utf8.RuneCountInString(instructions); n > 2048 {
		t.Errorf("the instructions have %d characters", n)
	}
	// test_a_system_on_a_cloud_triggers_terravision
	for _, phrase := range []string{"AWS", "Azure", "Google Cloud", "Lambda", "Mermaid"} {
		if !strings.Contains(instructions, phrase) {
			t.Errorf("the instructions do not mention %s", phrase)
		}
	}
}

func TestToolMeta(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	for _, tool := range listTools(t, s) {
		got, err := json.Marshal(tool.Meta)
		must(t, err)
		want := "null"
		switch tool.Name {
		case "render_graph", "generate_diagram":
			want = fmt.Sprintf(`{"ui":{"resourceUri":%q,"visibility":["model","app"]},"ui/resourceUri":%q}`, s.view.uri, s.view.uri)
		case "diagram_file":
			want = `{"ui":{"visibility":["app"]}}`
		case "open_diagram_file":
			want = `{"ui":{"visibility":["model","app"]}}`
		}
		if string(got) != want {
			t.Errorf("%s: _meta = %s, want %s", tool.Name, got, want)
		}
	}
}

func TestToolsFollowTheFormats(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	s.formats = func() []string { return []string{"svg", "drawio"} }
	c := connect(t, s, true, nil)
	list, err := c.ListTools(t.Context(), nil)
	must(t, err)
	for _, tool := range list.Tools {
		if tool.Name == "generate_interactive_html" {
			t.Error("generate_interactive_html is offered without the html format")
		}
	}
	// Without PNG there is no picture, but everything else.
	res := call(t, c, "render_graph", fields{"graph": small(), "format": "svg"})
	d := decode[diagram](t, res)
	if len(res.Content) != 1 || !strings.Contains(strings.Join(d.Warnings, " "), "no preview image") || d.Files["png"] != "" || d.Files["svg"] == "" {
		t.Errorf("%d blocks, %+v", len(res.Content), d)
	}
	wantError(t, call(t, c, "render_graph", fields{"graph": small()}), "Unsupported format 'png'. Supported: svg, drawio")
}

func TestViewResource(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, true, nil)
	list, err := c.ListResources(t.Context(), nil)
	must(t, err)
	if len(list.Resources) != 1 || list.Resources[0].URI != s.view.uri || list.Resources[0].MIMEType != uiMimeType {
		t.Fatalf("resources = %+v", list.Resources)
	}
	for _, uri := range []string{s.view.uri, "ui://gocasso/diagram-0123456789ab.html"} { // the second from before an update
		res, err := c.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: uri})
		must(t, err)
		page := res.Contents[0]
		if page.URI != uri || page.MIMEType != uiMimeType || page.Text != s.view.html {
			t.Errorf("%s: %s %s, %d bytes", uri, page.URI, page.MIMEType, len(page.Text))
		}
		meta, err := json.Marshal(page.Meta)
		must(t, err)
		if want := `{"ui":{"csp":{"resourceDomains":["data:"]},"permissions":{"clipboardWrite":{}},"prefersBorder":true}}`; string(meta) != want {
			t.Errorf("_meta = %s", meta)
		}
	}
	if _, err := c.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "ui://other/page.html"}); err == nil {
		t.Error("another address was served")
	}
}

// ── render_graph ──

func TestRenderGraph(t *testing.T) {
	t.Parallel()
	for _, withView := range []bool{true, false} {
		s := newServer(t, nil)
		res := call(t, connect(t, s, withView, nil), "render_graph", fields{"graph": small(), "outfile": "t", "title": "Orders <b>", "format": "svg"})
		d := decode[diagram](t, res)
		if d.NodeCount != 3 || d.EdgeCount != 2 || d.Provider != "aws" || d.Title != "Orders <b>" || d.Format != "svg" || len(d.Warnings) > 0 {
			t.Errorf("result = %+v", d)
		}
		out := s.OutputDir()
		want := map[string]string{
			"png": filepath.Join(out, "t.png"), "svg": filepath.Join(out, "t.svg"), "drawio": filepath.Join(out, "t.drawio"),
			"graph": filepath.Join(out, "t.tvg.json"),
		}
		if !maps.Equal(d.Files, want) || d.Path != want["svg"] || d.GraphPath != want["graph"] {
			t.Errorf("files = %v, path = %s", d.Files, d.Path)
		}
		if got := entries(t, out); !slices.Equal(got, []string{"t.drawio", "t.png", "t.svg", "t.tvg.json"}) {
			t.Errorf("the output folder has %v", got)
		}
		// test_an_app_with_the_view_is_told_not_to_open_the_image
		if withView != strings.Contains(d.Display, "Do not open the image") || withView == strings.Contains(d.Display, "open_diagram_file.") {
			t.Errorf("view %t: display = %q", withView, d.Display)
		}
		if !strings.Contains(textIn(t, res), `"title": "Orders <b>"`) {
			t.Error("the text has escapes for HTML")
		}
		if len(res.Content) != 2 {
			t.Fatalf("%d blocks", len(res.Content))
		}
		image := res.Content[1].(*mcp.ImageContent)
		if cfg, err := png.DecodeConfig(bytes.NewReader(image.Data)); err != nil || image.MIMEType != "image/png" || len(image.Data) > maxPreview || cfg.Width > 1568 {
			t.Errorf("preview: %s, %d bytes, %d wide, %v", image.MIMEType, len(image.Data), cfg.Width, err)
		}
	}
}

func TestRenderGraphOptions(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	// test_preview_can_be_turned_off, test_default_title, test_requested_format_is_added_to_the_set
	res := call(t, c, "render_graph", fields{"graph": small(), "preview": false, "format": " PDF "})
	d := decode[diagram](t, res)
	if len(res.Content) != 1 || d.Title != "Cloud Architecture Diagram" || d.Files["pdf"] != d.Path || d.Files["png"] == "" || d.Format != "pdf" {
		t.Errorf("%d blocks, %+v", len(res.Content), d)
	}
	if filepath.Base(d.Path) != "architecture.pdf" {
		t.Errorf("path = %s", d.Path)
	}
	// What sloppy clients send: null for a missing value, JSON in a string.
	res = call(t, c, "render_graph", fields{
		"graph": `{"aws_lambda_function.a": ["aws_sqs_queue.q", "aws_sqs_queue.q"]}`, "title": nil, "flows": nil, "fontsize": nil, "preview": false,
	})
	if d := decode[diagram](t, res); d.NodeCount != 2 || d.EdgeCount != 1 {
		t.Errorf("result = %+v", d)
	}
	// test_outfile_path_stays_in_the_output_dir
	d = decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "outfile": "../../escape", "preview": false}))
	if d.Path != filepath.Join(s.OutputDir(), "escape.png") {
		t.Errorf("path = %s", d.Path)
	}
}

// A rejected call says what is wrong and leaves no file behind.
func TestRenderGraphErrors(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	with := func(name string, v any) fields { return fields{"graph": small(), name: v} }
	for name, tt := range map[string]struct {
		args fields
		want string
	}{
		"no graph":            {fields{}, "graph"},
		"empty":               {fields{"graph": fields{}}, "non-empty JSON object"},
		"no object":           {fields{"graph": 3}, "graph"},
		"bad address":         {fields{"graph": fields{"not-an-address": []string{}}}, "not-an-address"},
		"bad target":          {fields{"graph": fields{"aws_s3_bucket.a": []string{"oops"}}}, "oops"},
		"capital":             {fields{"graph": fields{"Foo.bar": []string{}}}, "Foo.bar"},
		"dot in name":         {fields{"graph": fields{"aws_s3_bucket.my.bucket": []string{}}}, "aws_s3_bucket.my.bucket"},
		"space":               {fields{"graph": fields{"aws_s3_bucket.a b": []string{}}}, "aws_s3_bucket.a b"},
		"mixed providers":     {fields{"graph": fields{"aws_lambda_function.fn": []string{"azurerm_storage_account.sa"}}}, "Graph mixes aws_* and azurerm_* resources"},
		"format":              {with("format", "notaformat"), "Unsupported format 'notaformat'"},
		"html":                {with("format", "html"), "Unsupported format 'html'"},
		"outfile":             {with("outfile", ".."), "outfile must name a file"},
		"flows":               {with("flows", fields{"f": fields{"steps": []any{}}}), "Invalid flows"},
		"edge labels":         {with("edge_labels", fields{"a": "b"}), "Invalid edge_labels"},
		"attributes":          {with("attributes", fields{"aws_vpc.main": "x"}), "attributes"},
		"font size":           {with("fontsize", 0), "fontsize"},
		"unknown argument":    {with("colour", "red"), "colour"},
		"graph is a list":     {fields{"graph": []string{"aws_s3_bucket.a"}}, "graph"},
		"targets are no list": {fields{"graph": fields{"aws_s3_bucket.a": "aws_s3_bucket.b"}}, "graph"},
	} {
		t.Run(name, func(t *testing.T) { wantError(t, call(t, c, "render_graph", tt.args), tt.want) })
	}
	if got := entries(t, s.OutputDir()); len(got) > 0 {
		t.Errorf("files are left: %v", got)
	}
	// test_server_survives_a_failed_call
	decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "preview": false}))
}

// test_render_graph_warns_about_unknown_types_with_suggestions
func TestWarnings(t *testing.T) {
	t.Parallel()
	c := connect(t, newServer(t, nil), true, nil)
	d := decode[diagram](t, call(t, c, "render_graph", fields{"preview": false, "graph": fields{
		"aws_lamda_function.fn": []string{"aws_vpc.main", "aws_kms_key.k"},
	}}))
	all := strings.Join(d.Warnings, "\n")
	for _, part := range []string{"Did you mean aws_lambda_function", "aws_vpc is a container", "aws_group.shared_services"} {
		if !strings.Contains(all, part) {
			t.Errorf("no warning with %q in:\n%s", part, all)
		}
	}
}

func extras() fields {
	return fields{
		"flows": fields{"order": fields{"description": "An order", "steps": []any{
			fields{"resource": "tv_aws_users.u -> aws_lambda_function.api", "detail": "Request -> function"},
			fields{"resource": "aws_dynamodb_table.missing", "detail": "Nowhere"},
		}}},
		"edge_labels": fields{
			"aws_lambda_function.api -> aws_dynamodb_table.t": "Reads: orders",
			"tv_aws_users.u -> aws_dynamodb_table.t":          "No arrow",
		},
		"attributes": fields{"aws_lambda_function.api": fields{"label": "The API"}, "aws_vpc.none": fields{"cidr_block": "10.0.0.0/16"}},
	}
}

func TestExtras(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	args := extras()
	args["graph"], args["title"], args["preview"] = small(), "Orders", false
	d := decode[diagram](t, call(t, connect(t, s, true, nil), "render_graph", args))
	svg, err := os.ReadFile(d.Files["svg"])
	must(t, err)
	for _, part := range []string{"Request -&gt; function", "Reads: orders", "The API", "Orders"} {
		if !bytes.Contains(svg, []byte(part)) {
			t.Errorf("the SVG lacks %q", part)
		}
	}
	all := strings.Join(d.Warnings, "\n")
	for _, part := range []string{`Step 2 of flow`, "The label 'No arrow'", "aws_vpc.none"} {
		if !strings.Contains(all, part) {
			t.Errorf("no warning with %q in:\n%s", part, all)
		}
	}
	saved, err := os.ReadFile(d.Files["annotations"])
	must(t, err)
	if !strings.HasPrefix(string(saved), "# Written by gocasso ") || !strings.Contains(string(saved), "\nformat: \"0.3\"\ntitle: Orders\nflows:\n  order:\n    description: An order\n") {
		t.Errorf("annotations:\n%s", saved)
	}
}

// The order in which flows come decides their numbers.
func TestOrderOfFlowsAndNodesIsKept(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	raw := json.RawMessage(`{"preview": false,
		"graph": {"tv_aws_users.z": ["aws_sqs_queue.a"], "aws_sqs_queue.a": []},
		"flows": {"zebra": {"steps": [{"resource": "tv_aws_users.z", "detail": "first"}]},
		          "apple": {"steps": [{"resource": "aws_sqs_queue.a", "detail": "second"}]}}}`)
	d := decode[diagram](t, call(t, connect(t, s, true, nil), "render_graph", raw))
	for kind, order := range map[string][2]string{"annotations": {"zebra", "apple"}, "graph": {"tv_aws_users.z\":", "aws_sqs_queue.a\":"}} {
		data, err := os.ReadFile(d.Files[kind])
		must(t, err)
		if a, b := bytes.Index(data, []byte(order[0])), bytes.Index(data, []byte(order[1])); a < 0 || b < a {
			t.Errorf("%s:\n%s", kind, data)
		}
	}
}

// ── Terraform sources, replayed ──

func absolute(t *testing.T, path string) string {
	t.Helper()
	path, err := filepath.Abs(path)
	must(t, err)
	return path
}

func TestArchitectureGraph(t *testing.T) {
	t.Parallel()
	source := absolute(t, replaySource)
	c := connect(t, newServer(t, nil), false, nil)
	type result struct {
		GraphDict map[string][]string
		NodeCount int `json:"node_count"`
		EdgeCount int `json:"edge_count"`
		Provider  string
		Services  []string
		Count     int
	}
	full := decode[result](t, call(t, c, "generate_architecture_graph", fields{"source": source, "compat": "terravision"}))
	edges := 0
	for _, links := range full.GraphDict {
		edges += len(links)
	}
	if full.Provider != "aws" || full.NodeCount == 0 || full.NodeCount != len(full.GraphDict) || full.EdgeCount != edges {
		t.Errorf("%d nodes of %d, %d edges of %d", full.NodeCount, len(full.GraphDict), full.EdgeCount, edges)
	}
	// The recorded output of terravision graphdata.
	data, err := os.ReadFile(filepath.Join(filepath.Dir(source), "oracle-final.json"))
	must(t, err)
	var want map[string][]string
	must(t, json.Unmarshal(data, &want))
	if fmt.Sprint(full.GraphDict) != fmt.Sprint(want) {
		t.Error("the graph is not that of the graphdata command")
	}
	simple := decode[result](t, call(t, c, "generate_architecture_graph", fields{"source": source, "simplified": true}))
	if simple.NodeCount > full.NodeCount {
		t.Errorf("simplified has %d nodes, more than %d", simple.NodeCount, full.NodeCount)
	}
	services := decode[result](t, call(t, c, "generate_architecture_graph", fields{"source": source, "services_only": true}))
	if services.Count == 0 || services.Count != len(services.Services) || strings.Contains(strings.Join(services.Services, ""), ".") {
		t.Errorf("services = %v", services.Services)
	}
}

// Several root modules, from plans that exist: the function of one unit is linked
// to the queue of another, and group_by makes a box for each unit.
func TestStack(t *testing.T) {
	t.Parallel()
	example := absolute(t, "../../examples/16-multi-unit-stack")
	c := connect(t, newServer(t, nil), false, nil)
	args := fields{"source": filepath.Join(example, "live"), "stack_plans": filepath.Join(example, "plans")}
	type result struct {
		GraphDict map[string][]string
		Warnings  []string
	}
	r := decode[result](t, call(t, c, "generate_architecture_graph", args))
	if !slices.Contains(r.GraphDict["aws_lambda_function.api"], "aws_sqs_queue.shipments") {
		t.Errorf("%v", r.GraphDict)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "alarms -> app") {
		t.Errorf("%q", r.Warnings)
	}
	args["group_by"] = "unit"
	if r = decode[result](t, call(t, c, "generate_architecture_graph", args)); !slices.Contains(r.GraphDict["aws_group.unit-messaging"], "aws_sqs_queue.shipments") {
		t.Errorf("%v", r.GraphDict)
	}
	args["preview"], args["format"] = false, "svg"
	d := decode[diagram](t, call(t, c, "generate_diagram", args))
	data, err := os.ReadFile(d.Path)
	must(t, err)
	if !strings.Contains(string(data), "Declared dependency") {
		t.Error("the picture has no lines between units")
	}
	args["group_by"] = "team"
	wantError(t, call(t, c, "generate_diagram", args), `unknown grouping "team"`)
	manifest := fields{"source": "", "stack": filepath.Join(example, "remote-state", "stack.yml"), "stack_map": filepath.Join(example, "remote-state", "state-map.yml")}
	if r = decode[result](t, call(t, c, "generate_architecture_graph", manifest)); !slices.Contains(r.GraphDict["aws_subnet.app"], "aws_instance.worker") {
		t.Errorf("%v", r.GraphDict)
	}
}

// The two inputs for corrections, the server's environment, and the report of what
// they did.
func TestCorrections(t *testing.T) {
	t.Parallel()
	source := absolute(t, replaySource)
	type report struct {
		GraphDict   map[string][]string
		Corrections struct{ Active, Changed []string }
	}
	ask := func(c *mcp.ClientSession, more fields) report {
		args := fields{"source": source}
		maps.Copy(args, more)
		return decode[report](t, call(t, c, "generate_architecture_graph", args))
	}
	c := connect(t, newServer(t, nil), false, nil)
	def, exact := ask(c, nil), ask(c, fields{"compat": "terravision"})
	if len(def.Corrections.Active) == 0 || !slices.Contains(def.Corrections.Changed, "KW-08") {
		t.Errorf("by default: %+v", def.Corrections)
	}
	if len(exact.Corrections.Active)+len(exact.Corrections.Changed) > 0 || fmt.Sprint(exact.GraphDict) == fmt.Sprint(def.GraphDict) {
		t.Errorf("compat: %+v", exact.Corrections)
	}
	some := ask(c, fields{"corrections": []string{"KW-08=off", "KW-03=on"}})
	if on := some.Corrections.Active; slices.Contains(on, "KW-08") || !slices.Contains(on, "KW-03") || !slices.Contains(on, "KW-10") {
		t.Errorf("changed by hand: %+v", some.Corrections)
	}
	for _, tool := range []string{"generate_architecture_graph", "generate_diagram", "generate_interactive_html"} {
		wantError(t, call(t, c, tool, fields{"source": source, "corrections": []string{"KW-99"}}), "there is no correction KW-99")
		wantError(t, call(t, c, tool, fields{"source": source, "compat": "x"}), `unknown profile "x"`)
	}
	args := fields{"source": source, "preview": false}
	if d := decode[report](t, call(t, c, "generate_diagram", args)); fmt.Sprint(d.Corrections) != fmt.Sprint(def.Corrections) {
		t.Errorf("generate_diagram: %+v", d.Corrections)
	}
	env := connect(t, newServer(t, func(c *Config) { c.Environ = append(c.Environ, "GOCASSO_COMPAT=terravision") }), false, nil)
	if r := ask(env, nil); len(r.Corrections.Active) > 0 {
		t.Errorf("GOCASSO_COMPAT: %+v", r.Corrections)
	}
	if r := ask(env, fields{"compat": "default"}); fmt.Sprint(r) != fmt.Sprint(def) {
		t.Errorf("the environment wins over the argument: %+v", r.Corrections)
	}
}

// A call can ask for strict redaction, and a server that is strict stays so.
func TestStrictRedaction(t *testing.T) {
	t.Parallel()
	infra := absolute(t, "../../examples/07-modules-count-foreach/infra")
	args := func(more fields) fields {
		a := fields{"source": infra, "planfile": filepath.Join(infra, "plan.json"), "graphfile": filepath.Join(infra, "graph.dot")}
		maps.Copy(a, more)
		return a
	}
	strict := func(c *Config) { c.Redact = "strict" }
	fromEnvironment := func(c *Config) { c.Environ = append(c.Environ, "GOCASSO_REDACT=strict") }
	for name, tt := range map[string]struct {
		config func(*Config)
		redact string
		strict bool
	}{
		"default": {nil, "", false}, "standard": {nil, "standard", false}, "asked for": {nil, "strict", true},
		"server": {strict, "", true}, "cannot be undone": {strict, "standard", true}, "environment": {fromEnvironment, "standard", true},
	} {
		c := connect(t, newServer(t, tt.config), false, nil)
		text := textIn(t, call(t, c, "generate_architecture_graph", args(fields{"redact": tt.redact})))
		if got := strings.Contains(text, "key-1") && !strings.Contains(text, "invoices"); got != tt.strict {
			t.Errorf("%s: strict is %v: %.300s", name, got, text)
		}
		page := decode[struct{ Path string }](t, call(t, c, "generate_interactive_html", args(fields{"redact": tt.redact})))
		data, err := os.ReadFile(page.Path)
		must(t, err)
		if got := !bytes.Contains(data, []byte("invoices")) && !bytes.Contains(data, []byte("ami-0123456789abcdef0")); got != tt.strict {
			t.Errorf("%s: the page is strict: %v", name, got)
		}
	}
	c := connect(t, newServer(t, nil), false, nil)
	d := decode[diagram](t, call(t, c, "generate_diagram", args(fields{"redact": "strict", "preview": false})))
	for format, file := range d.Files {
		if data, err := os.ReadFile(file); err != nil || bytes.Contains(data, []byte("invoices")) { //nolint:gosec // G304: a file of the server under test
			t.Errorf("%s has a key: %v", format, err)
		}
	}
	wantError(t, call(t, c, "generate_architecture_graph", args(fields{"redact": "all"})), `unknown redaction "all"; there are standard, strict`)
	if _, err := New(Config{LaunchDir: t.TempDir(), Opener: &desk{}, Redact: "none"}); err == nil {
		t.Error("a server with an unknown mode")
	}
}

// compat is about the drawing too: TerraVision draws no arrow from a shared
// service (KW-56).
func TestCompatDrawing(t *testing.T) {
	t.Parallel()
	source := filepath.Join(t.TempDir(), "shared.tvg.json")
	must(t, os.WriteFile(source, []byte(`{"aws_acm_certificate.cert": ["aws_lb.web"], "aws_lb.web": ["aws_eip.ip"]}`), 0o600))
	arrows := func(c *mcp.ClientSession, compat string) int {
		d := decode[diagram](t, call(t, c, "generate_diagram", fields{"source": source, "preview": false, "compat": compat}))
		svg, err := os.ReadFile(d.Files["svg"])
		must(t, err)
		return bytes.Count(svg, []byte(`class="edge"`))
	}
	c := connect(t, newServer(t, nil), false, nil)
	if def, exact := arrows(c, ""), arrows(c, "terravision"); def != 2 || exact != 1 {
		t.Errorf("%d arrows by default, %d with compat", def, exact)
	}
	env := connect(t, newServer(t, func(c *Config) { c.Environ = append(c.Environ, "GOCASSO_COMPAT=terravision") }), false, nil)
	if n := arrows(env, ""); n != 1 {
		t.Errorf("GOCASSO_COMPAT: %d arrows", n)
	}
}

func TestGenerateDiagram(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, true, nil)
	args := fields{"source": absolute(t, replaySource), "format": "drawio", "outfile": "out", "preview": false}
	d := decode[diagram](t, call(t, c, "generate_diagram", args))
	if d.Path != filepath.Join(s.OutputDir(), "out-aws.drawio") || d.NodeCount != 0 || !strings.Contains(d.NextStep, "generate_interactive_html") {
		t.Errorf("result = %+v", d)
	}
	// The graph that was saved can be drawn again, and has no suffix then.
	again := decode[diagram](t, call(t, c, "generate_diagram", fields{"source": d.Files["graph"], "outfile": "again", "preview": false}))
	if filepath.Base(again.Path) != "again.png" || !strings.Contains(again.NextStep, "to write Terraform") {
		t.Errorf("result = %+v", again)
	}
	// Drawn again in place, the source stays.
	before, err := os.ReadFile(again.Files["graph"])
	must(t, err)
	in := decode[diagram](t, call(t, c, "generate_diagram", fields{"source": again.Files["graph"], "outfile": "again", "preview": false}))
	after, err := os.ReadFile(again.Files["graph"])
	must(t, err)
	if in.Path != again.Path || !bytes.Equal(before, after) {
		t.Errorf("path = %s", in.Path)
	}
	wantError(t, call(t, c, "generate_diagram", fields{"source": "/nonexistent/terraform"}), filepath.FromSlash("/nonexistent/terraform"))
	wantError(t, call(t, c, "generate_diagram", fields{"source": " "}), "source must name")
	wantError(t, call(t, c, "generate_architecture_graph", fields{"source": "missing.json"}), "missing.json")
}

// Plan files need the code they are from, but no Terraform and no credentials.
// All paths start from the launch directory.
func TestPlanFiles(t *testing.T) {
	t.Parallel()
	s := newServer(t, func(c *Config) { c.LaunchDir = absolute(t, "../../testdata/plans"); c.OutputDir = t.TempDir() })
	c := connect(t, s, true, nil)
	args := fields{"source": "hybrid_network", "planfile": "hybrid_network/plan.json", "graphfile": "./hybrid_network/graph.dot", "preview": false, "compat": "terravision"}
	d := decode[diagram](t, call(t, c, "generate_diagram", args))
	if filepath.Base(d.Path) != "architecture-aws.png" || !strings.Contains(d.NextStep, "generate_interactive_html") {
		t.Errorf("result = %+v", d)
	}
	got, err := os.ReadFile(d.Files["graph"])
	must(t, err)
	want, err := os.ReadFile("../engine/testdata/hybrid_network.tvg.json") // recorded from terravision graphdata
	must(t, err)
	if !bytes.Equal(got, want) {
		t.Error("the graph is not that of the reference")
	}
	wantError(t, call(t, c, "generate_diagram", fields{"source": "hybrid_network", "planfile": "none.json", "graphfile": "hybrid_network/graph.dot"}),
		filepath.Join(s.cfg.LaunchDir, "none.json"))
	wantError(t, call(t, c, "generate_architecture_graph", fields{"source": "no-such-folder"}), "Source directory not found")
}

func TestInteractiveHTML(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, true, nil)
	type result struct {
		Path, Provider string
		Messages       []string
		NextStep       string `json:"next_step"`
	}
	d := decode[result](t, call(t, c, "generate_interactive_html", fields{"source": absolute(t, replaySource), "outfile": "page", "title": "My page"}))
	if d.Path != filepath.Join(s.OutputDir(), "page-aws.html") || d.Provider != "aws" || !strings.Contains(d.NextStep, "statefile") {
		t.Errorf("result = %+v", d)
	}
	page, err := os.ReadFile(d.Path)
	must(t, err)
	if !bytes.Contains(bytes.ToLower(page[:200]), []byte("<html")) || !bytes.Contains(page, []byte("My page")) {
		t.Errorf("the page begins with %q", page[:200])
	}
	decode[fields](t, call(t, c, "open_diagram_file", fields{"path": d.Path}))
	wantError(t, call(t, c, "generate_interactive_html", fields{"source": absolute(t, replaySource), "security": "nope"}), "nope")
	wantError(t, call(t, c, "generate_interactive_html", fields{"source": absolute(t, replaySource), "statefile": "missing.json"}), "missing.json")
}

// ── Files ──

func TestFileTools(t *testing.T) {
	t.Parallel()
	d := &desk{}
	s := newServer(t, func(c *Config) { c.Opener = d })
	c := connect(t, s, true, nil)
	files := decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "outfile": "t", "preview": false})).Files
	for kind, mimeType := range map[string]string{
		"svg": "image/svg+xml", "graph": "application/json", "drawio": "application/vnd.jgraph.mxfile", "png": "image/png",
	} {
		want, err := os.ReadFile(files[kind])
		must(t, err)
		got := decode[struct{ Name, MimeType, Text, Blob string }](t, call(t, c, "diagram_file", fields{"path": files[kind]}))
		if kind == "png" {
			blob, err := base64.StdEncoding.DecodeString(got.Blob)
			must(t, err)
			got.Text = string(blob)
		}
		if got.Name != filepath.Base(files[kind]) || got.MimeType != mimeType || got.Text != string(want) {
			t.Errorf("%s: %s %s, %d bytes", kind, got.Name, got.MimeType, len(got.Text))
		}
	}
	decode[fields](t, call(t, c, "open_diagram_file", fields{"path": files["png"]}))
	decode[fields](t, call(t, c, "open_diagram_file", fields{"path": files["drawio"], "reveal": true}))
	if want := []string{"t.png reveal=false", "t.drawio reveal=true"}; !slices.Equal(d.opened, want) {
		t.Errorf("opened %v", d.opened)
	}
	must(t, os.WriteFile(filepath.Join(s.OutputDir(), "service-account.json"), []byte(`{"private_key": "x"}`), 0o600))
	refused := []string{filepath.Join(s.OutputDir(), "service-account.json"), "/etc/passwd"}
	if runtime.GOOS != "windows" { // which takes out .. first, and then this is our own file
		refused = append(refused, files["png"]+"/../t.png")
	}
	for _, path := range refused {
		wantError(t, call(t, c, "diagram_file", fields{"path": path}), errNotOurs.Error())
		wantError(t, call(t, c, "open_diagram_file", fields{"path": path}), errNotOurs.Error())
	}
	if len(d.opened) != 2 {
		t.Errorf("a refused file was opened: %v", d.opened)
	}
	// Without an app for the file, the user gets the path.
	d.err = errors.New("no application")
	wantError(t, call(t, c, "open_diagram_file", fields{"path": files["drawio"]}), "It is at "+files["drawio"]+". No app may be installed for draw.io")
	// A restart does not cut the buttons of older diagrams off.
	next, err := New(Config{LaunchDir: s.cfg.LaunchDir, OutputDir: "diagrams", IndexDir: s.cfg.IndexDir, Opener: d})
	must(t, err)
	defer next.Close()
	decode[fields](t, call(t, connect(t, next, true, nil), "diagram_file", fields{"path": files["svg"]}))
}

// Both tools that take the path of a diagram file follow one rule: a relative path
// starts from the output folder, wherever the server was launched, and only what
// is in that folder and ours is served.
func TestPathsOfFileTools(t *testing.T) {
	t.Parallel()
	d := &paths{}
	s := newServer(t, func(c *Config) { c.Opener = d })
	c := connect(t, s, true, nil)
	file := decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "outfile": "orders", "preview": false})).Files["svg"]
	want, err := os.ReadFile(file) //nolint:gosec // G304: our own file
	must(t, err)

	outside := t.TempDir()
	must(t, os.WriteFile(filepath.Join(outside, "orders.svg"), []byte("secret"), 0o600))
	must(t, os.WriteFile(filepath.Join(s.OutputDir(), "foreign.svg"), []byte("secret"), 0o600))
	must(t, os.WriteFile(filepath.Join(s.cfg.LaunchDir, "launch.svg"), []byte("secret"), 0o600))
	good := []string{file, "orders.svg", "./orders.svg", "../diagrams/orders.svg"}
	bad := map[string]string{
		"absolute outside": filepath.Join(outside, "orders.svg"), "relative foreign": "foreign.svg",
		"absolute foreign": filepath.Join(s.OutputDir(), "foreign.svg"), "from the launch folder": "launch.svg",
		"escape": "../launch.svg", "absolute escape": s.OutputDir() + "/../launch.svg", "missing": "missing.svg", "folder": ".",
	}
	if runtime.GOOS != "windows" { // where making links needs a privilege
		must(t, os.Symlink(outside, filepath.Join(s.OutputDir(), "way-out")))
		must(t, os.Symlink(filepath.Join(outside, "orders.svg"), filepath.Join(s.OutputDir(), "link.svg")))
		must(t, os.Symlink(s.OutputDir(), filepath.Join(outside, "way-in")))
		good = append(good, filepath.Join(outside, "way-in", "orders.svg"))
		bad["link to a folder"], bad["absolute link to a folder"] = "way-out/orders.svg", filepath.Join(s.OutputDir(), "way-out", "orders.svg")
		bad["link to a file"], bad[".. behind a link"] = "link.svg", "way-out/../orders.svg"
	}
	for _, path := range good {
		got := decode[fileResult](t, call(t, c, "diagram_file", fields{"path": path}))
		if got.Name != "orders.svg" || got.Text != string(want) {
			t.Errorf("diagram_file %s: %s, %d bytes", path, got.Name, len(got.Text))
		}
		// The desktop gets the full path, whatever was asked for.
		d.opened = nil
		if got := decode[openResult](t, call(t, c, "open_diagram_file", fields{"path": path})); got.Opened != file || !slices.Equal(d.opened, []string{file}) {
			t.Errorf("open_diagram_file %s: %+v, opened %v", path, got, d.opened)
		}
	}
	d.opened = nil
	for name, path := range bad {
		for _, tool := range []string{"diagram_file", "open_diagram_file"} {
			t.Log(name, tool)
			wantError(t, call(t, c, tool, fields{"path": path}), errNotOurs.Error())
		}
	}
	if len(d.opened) != 0 {
		t.Errorf("a refused file was opened: %v", d.opened)
	}
}

// paths records the full paths that would be opened.
type paths struct{ opened []string }

func (p *paths) Open(_ context.Context, file string, _ bool) error {
	p.opened = append(p.opened, file)
	return nil
}

// ── KW-60 to KW-65 ──

// project is one of several diagrams that must not influence each other.
type project struct {
	args fields
	file string // its annotation file, for generate_diagram
}

func projects() []project {
	graph := func(name string) fields {
		return fields{
			"aws_vpc." + name:             []string{"aws_lambda_function." + name},
			"aws_lambda_function." + name: []string{"aws_sqs_queue." + name},
		}
	}
	label := func(name string) string { return "aws_lambda_function." + name + " -> aws_sqs_queue." + name }
	return []project{
		{args: fields{
			"graph": graph("alpha"), "title": "CONFIDENTIAL Alpha", "fontsize": 60, "iconsize": 200,
			"edge_labels": fields{label("alpha"): "Alpha label"}, "attributes": fields{"aws_vpc.alpha": fields{"cidr_block": "10.1.0.0/16"}},
			"flows": fields{"alpha": fields{"steps": []any{fields{"resource": "aws_sqs_queue.alpha", "detail": "Alpha step"}}}},
		}, file: "title: Alpha file\nfontsize: 50\n"},
		{args: fields{"graph": graph("beta")}},
		{args: fields{"graph": graph("alpha")}, file: "update:\n  aws_vpc.alpha:\n    cidr_block: 10.9.0.0/16\n"}, // the same nodes as the first
		{args: fields{"graph": graph("gamma"), "title": "Gamma", "fontsize": 14}, file: "title: Gamma file\n"},
	}
}

// contents returns what is in the files of a result, without their names: the
// footer has those, so the calls name their files alike.
func contents(t *testing.T, d diagram) map[string]string {
	t.Helper()
	out := map[string]string{"title": d.Title, "warnings": strings.Join(d.Warnings, "\n")}
	for kind, path := range d.Files {
		data, err := os.ReadFile(path) //nolint:gosec // a test
		must(t, err)
		out[kind] = string(data)
	}
	return out
}

func sameContents(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for _, kind := range slices.Sorted(maps.Keys(want)) {
		if got[kind] != want[kind] {
			t.Errorf("%s: %s differs from the same call on a server of its own", what, kind)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d kinds of content, want %d", what, len(got), len(want))
	}
}

// Every project is drawn alone on a new server, and then with the others on one
// server: in turns, and all at once. The files must be the same to the byte.
func TestNothingIsSharedBetweenCalls(t *testing.T) {
	t.Parallel()
	all := projects()
	render := func(c *mcp.ClientSession, i int, name string) (diagram, error) {
		args := maps.Clone(all[i].args)
		args["outfile"], args["preview"] = name, false
		res, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "render_graph", Arguments: args})
		if err != nil {
			return diagram{}, err
		}
		if res.IsError {
			return diagram{}, errors.New(textIn(t, res))
		}
		return decode[diagram](t, res), nil
	}
	alone := make([]map[string]string, len(all))
	for i := range all {
		d, err := render(connect(t, newServer(t, nil), false, nil), i, fmt.Sprintf("p%d", i))
		must(t, err)
		alone[i] = contents(t, d)
	}
	if alone[0]["svg"] == alone[2]["svg"] || !strings.Contains(alone[0]["svg"], "CONFIDENTIAL") {
		t.Fatal("the projects do not differ")
	}

	c := connect(t, newServer(t, nil), false, nil)
	for round := range 2 {
		for i := range all {
			d, err := render(c, i, fmt.Sprintf("p%d", i))
			must(t, err)
			sameContents(t, fmt.Sprintf("in turns, round %d, project %d", round, i), contents(t, d), alone[i])
		}
	}

	c = connect(t, newServer(t, nil), false, nil)
	results := make([]diagram, 3*len(all))
	var wg sync.WaitGroup
	for n := range results {
		wg.Go(func() {
			i := n % len(all)
			// The folder part is dropped, so four names are used three times each.
			d, err := render(c, i, fmt.Sprintf("x%d/p%d", n, i))
			if err != nil {
				t.Error(err)
			}
			results[n] = d
		})
	}
	wg.Wait()
	for n, d := range results {
		i := n % len(all)
		if filepath.Base(d.Path) == fmt.Sprintf("p%d.png", i) { // the others have another name in the footer
			got := contents(t, d)
			// A later call of the same name may have replaced it: with the same.
			sameContents(t, fmt.Sprintf("at once, call %d", n), got, alone[i])
		}
		for _, kind := range []string{"graph", "annotations"} { // without a footer
			if path := d.Files[kind]; path != "" || alone[i][kind] != "" {
				if data, err := os.ReadFile(path); err != nil || string(data) != alone[i][kind] { //nolint:gosec // a test
					t.Errorf("at once, call %d: %s is that of another call: %v", n, kind, err)
				}
			}
		}
		if want := alone[i]["title"]; d.Title != want {
			t.Errorf("call %d has the title %q, want %q", n, d.Title, want)
		}
	}
}

// KW-60 with annotation files: that of one project is not applied to the next.
func TestAnnotationFilesStayWithTheirProject(t *testing.T) {
	t.Parallel()
	draw := func(s *Server, c *mcp.ClientSession, i int) map[string]string {
		p := projects()[i]
		name := fmt.Sprintf("p%d", i)
		data, err := json.Marshal(p.args["graph"])
		must(t, err)
		must(t, os.WriteFile(filepath.Join(s.cfg.LaunchDir, name+".tvg.json"), data, 0o600))
		args := fields{"source": name + ".tvg.json", "outfile": name, "preview": false}
		if p.file != "" {
			must(t, os.WriteFile(filepath.Join(s.cfg.LaunchDir, name+".yml"), []byte(p.file), 0o600))
			args["annotate"] = name + ".yml"
		}
		return contents(t, decode[diagram](t, call(t, c, "generate_diagram", args)))
	}
	shared := newServer(t, nil)
	c := connect(t, shared, false, nil)
	for i := range projects() {
		s := newServer(t, nil)
		want := draw(s, connect(t, s, false, nil), i)
		sameContents(t, fmt.Sprintf("project %d", i), draw(shared, c, i), want)
	}
}

// KW-63: every shipped manifest of TerraVision sets --output-dir ./diagrams, and
// then two of the tools looked for ./tf in ./diagrams/tf.
func TestPathsStartFromTheLaunchDirectory(t *testing.T) {
	t.Parallel()
	launch := t.TempDir()
	s := newServer(t, func(c *Config) { c.LaunchDir, c.OutputDir = launch, "./diagrams" })
	c := connect(t, s, false, nil)
	data, err := os.ReadFile(replaySource)
	must(t, err)
	must(t, os.Mkdir(filepath.Join(launch, "tf"), 0o700))
	must(t, os.WriteFile(filepath.Join(launch, "tf", "tfdata.json"), data, 0o600)) //nolint:gosec // a test
	must(t, os.WriteFile(filepath.Join(launch, "tf", "g.tvg.json"), []byte(`{"aws_vpc.main": ["aws_sqs_queue.q"]}`), 0o600))
	must(t, os.WriteFile(filepath.Join(launch, "notes.yml"), []byte("title: From the file\n"), 0o600))
	for _, tool := range []string{"generate_architecture_graph", "generate_diagram", "generate_interactive_html"} {
		if res := call(t, c, tool, fields{"source": "./tf/tfdata.json"}); res.IsError {
			t.Errorf("%s: %s", tool, textIn(t, res))
		}
	}
	d := decode[diagram](t, call(t, c, "generate_diagram", fields{"source": "tf/g.tvg.json", "annotate": "notes.yml", "preview": false}))
	if d.Title != "From the file" {
		t.Errorf("title = %q", d.Title)
	}
	resolved, err := filepath.EvalSymlinks(launch)
	must(t, err)
	if filepath.Dir(d.Path) != filepath.Join(resolved, "diagrams") {
		t.Errorf("written to %s", d.Path)
	}
	// A file in the output folder is not found by its bare name.
	wantError(t, call(t, c, "generate_diagram", fields{"source": filepath.Base(d.Files["graph"])}), "read graph: open ")
	if got := entries(t, launch); !slices.Equal(got, []string{"diagrams", "notes.yml", "tf"}) {
		t.Errorf("the launch directory has %v", got)
	}
}

// KW-64: calls at the same time with the same name each keep their own files.
func TestConcurrentCallsWithOneName(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	for _, outfile := range []any{nil, "same"} {
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Go(func() {
				node := fmt.Sprintf("aws_sqs_queue.queue%d", i)
				args := fields{"graph": fields{node: []string{}}, "outfile": outfile, "title": node, "preview": false}
				res, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "render_graph", Arguments: args})
				if err != nil || res.IsError {
					t.Error(err, res)
					return
				}
				d := decode[diagram](t, res)
				if d.Title != node {
					t.Errorf("title = %q", d.Title)
				}
				if outfile != nil {
					return // may have been replaced since, by a call that began later
				}
				for _, kind := range []string{"graph", "svg", "drawio"} {
					if data, err := os.ReadFile(d.Files[kind]); err != nil || !bytes.Contains(data, []byte(strings.TrimPrefix(node, "aws_sqs_queue."))) && !bytes.Contains(data, []byte(node)) {
						t.Errorf("%s is not of %s: %v", d.Files[kind], node, err)
					}
				}
			})
		}
		wg.Wait()
	}
	// Each set of files belongs together, whichever call wrote it.
	graphs, err := filepath.Glob(filepath.Join(s.OutputDir(), "*.tvg.json"))
	must(t, err)
	if len(graphs) < 7 {
		t.Errorf("%d diagrams", len(graphs))
	}
	name := regexp.MustCompile(`aws_sqs_queue\.queue\d`)
	for _, file := range graphs {
		data, err := os.ReadFile(file) //nolint:gosec // a test
		must(t, err)
		svg, err := os.ReadFile(strings.TrimSuffix(file, ".tvg.json") + ".svg")
		must(t, err)
		if node := name.Find(data); node == nil || !bytes.Contains(svg, node) {
			t.Errorf("%s has %s, its SVG another", file, node)
		}
	}
}

// KW-65: a call can be cancelled, also while it waits, and has a time limit.
func TestCancellationAndTimeLimit(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	for range maxRunning {
		s.running <- struct{}{} // others are drawing
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "render_graph", Arguments: fields{"graph": small()}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("CallTool = %v", err)
	}
	<-s.running
	if got := entries(t, s.OutputDir()); len(got) > 0 {
		t.Errorf("a cancelled call wrote %v", got)
	}
	decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "preview": false})) // the place was given back

	limited := newServer(t, func(c *Config) { c.Timeout = time.Millisecond })
	res := call(t, connect(t, limited, false, nil), "generate_diagram", fields{"source": absolute(t, replaySource)})
	wantError(t, res, "stopped after the time limit of 1ms (GOCASSO_TIMEOUT_MINUTES)")
	if got := entries(t, limited.OutputDir()); len(got) > 0 {
		t.Errorf("a stopped call wrote %v", got)
	}
}

func TestProgress(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var got []string
	last := 0.0
	opt := &mcp.ClientOptions{ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
		mu.Lock()
		defer mu.Unlock()
		if req.Params.Progress <= last {
			t.Errorf("progress goes from %v to %v", last, req.Params.Progress)
		}
		last = req.Params.Progress
		got = append(got, req.Params.Message)
	}}
	s := newServer(t, nil)
	s.heartbeat = 10 * time.Millisecond
	c := connect(t, s, false, opt)
	decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "preview": false}))
	params := &mcp.CallToolParams{Name: "render_graph", Arguments: fields{"graph": small(), "preview": false}}
	mu.Lock()
	if len(got) > 0 {
		t.Errorf("progress nobody asked for: %v", got)
	}
	mu.Unlock()
	params.SetProgressToken("p")
	res, err := c.CallTool(t.Context(), params)
	must(t, err)
	decode[diagram](t, res)
	mu.Lock()
	defer mu.Unlock()
	stages := slices.DeleteFunc(slices.Clone(got), func(m string) bool { return strings.HasSuffix(m, "s)") })
	if want := []string{"Reading the graph", "Drawing", "Saving"}; !slices.Equal(stages, want) {
		t.Errorf("stages = %v", stages)
	}
	if len(got) == len(stages) {
		t.Error("no sign of life between the stages")
	}
}

func TestPanicFailsTheCallOnly(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "x"}}
	if _, err := s.do(t.Context(), req, func(context.Context, job) error { panic("boom") }); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("do = %v", err)
	}
	decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "preview": false}))
}

// Also outside the part of a call that draws, and in the desktop's opener.
func TestPanicInAnyToolFailsTheCallOnly(t *testing.T) {
	t.Parallel()
	s := newServer(t, func(cfg *Config) { cfg.Opener = brokenDesk{} })
	s.lookPath = func(string) (string, error) { panic("no path") }
	c := connect(t, s, false, nil)
	d := decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "preview": false}))
	wantError(t, call(t, c, "open_diagram_file", fields{"path": d.Path}), "internal error in gocasso: no desktop")
	wantError(t, call(t, c, "diagram_guide", fields{"provider": "aws"}), "internal error in gocasso: no path")
	s.now = func() time.Time { panic("no clock") }
	s.cfg.Environ = nil
	wantError(t, call(t, c, "render_graph", fields{"graph": small(), "preview": false}), "internal error in gocasso: no clock")
	decode[fields](t, call(t, c, "diagram_file", fields{"path": d.Files["graph"]}))
}

type brokenDesk struct{}

func (brokenDesk) Open(context.Context, string, bool) error { panic("no desktop") }

// A token in a tag ended the server with a stack overflow, which nothing can
// recover from.
func TestTokenInATag(t *testing.T) {
	t.Parallel()
	const token = "ghp_FAKEfake0123456789FAKEfake0123456789" //nolint:gosec // G101: made up
	source := filepath.Join(t.TempDir(), "tfdata.json")
	data, err := os.ReadFile(replaySource)
	must(t, err)
	v, err := graph.DecodeJSON(data)
	must(t, err)
	planted := 0
	for _, part := range []string{"meta_data", "original_metadata"} {
		nodes := v.(*graph.Dict).GetDict(part)
		for node := range nodes.All() {
			tags := &graph.Dict{}
			tags.Set("deploy", graph.Str(token))
			nodes.GetDict(node).Set("tags", tags)
		}
	}
	for _, x := range v.(*graph.Dict).GetDict("plandata").GetList("resource_changes").Items {
		if tags := x.(*graph.Dict).GetDict("change").GetDict("after").GetDict("tags"); tags != nil {
			tags.Set("deploy", graph.Str(token))
			planted++
		}
	}
	if planted == 0 {
		t.Fatal("no tags to put the token in")
	}
	must(t, os.WriteFile(source, graph.EncodeJSON(v, graph.JSONFormat{}), 0o600)) //nolint:gosec // G703: in a folder of the test
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	d := decode[struct{ Path string }](t, call(t, c, "generate_interactive_html", fields{"source": source, "outfile": "page"}))
	page, err := os.ReadFile(d.Path)
	must(t, err)
	if bytes.Contains(page, []byte(token)) || !bytes.Contains(page, []byte(`"deploy":"(sensitive)"`)) {
		t.Error("the token is in the page, or the tag is not")
	}
	decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "preview": false}))
}

// Annotations saved with one diagram do not stay next to another of its name.
func TestStaleAnnotations(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	draw := func(more fields) diagram {
		t.Helper()
		args := fields{"graph": small(), "preview": false, "outfile": "web"}
		maps.Copy(args, more)
		return decode[diagram](t, call(t, c, "render_graph", args))
	}
	file := draw(extras()).Files["annotations"]
	exists := func() bool { _, err := os.Lstat(file); return err == nil }
	if !exists() {
		t.Fatal("no annotations were saved")
	}

	// A page of the same name leaves the pair of graph and annotations alone.
	decode[fields](t, call(t, c, "generate_interactive_html", fields{"source": strings.TrimSuffix(file, annotationsEnding) + graphEnding, "outfile": "web"}))
	if !exists() {
		t.Error("the page took the annotations of the graph away")
	}
	// Without a name, nothing is replaced or removed, even if only this file is left.
	other := draw(fields{"outfile": "architecture", "edge_labels": extras()["edge_labels"]})
	for _, f := range other.Files {
		if f != other.Files["annotations"] {
			must(t, os.Remove(f))
		}
	}
	d := decode[diagram](t, call(t, c, "render_graph", fields{"graph": small(), "preview": false}))
	if _, err := os.Lstat(other.Files["annotations"]); err != nil || filepath.Base(d.Path) != "architecture-2.png" {
		t.Errorf("without a name: %v, %s", err, d.Path)
	}

	if d := draw(nil); exists() || d.Files["annotations"] != "" || len(d.Warnings) > 0 || filepath.Base(d.Path) != "web.png" {
		t.Errorf("the old annotations are still there: %v, %+v", exists(), d)
	}
	if r := s.store.load("web"); r["web"+annotationsEnding] != "" {
		t.Error("the removed file is still on record")
	}

	// Edited or written by hand.
	must(t, os.WriteFile(file, []byte("title: Mine\n"), 0o600))
	d = draw(nil)
	if text := fileText(t, file); text != "title: Mine\n" || !strings.Contains(strings.Join(d.Warnings, "\n"), "web.annotations.yml was not used") {
		t.Errorf("a file by hand: %q, warnings %q", text, d.Warnings)
	}
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a test
	must(t, err)
	return string(data)
}

func TestFooterHidesCredentials(t *testing.T) {
	t.Parallel()
	f, err := newServer(t, nil).footer("https://user:token@github.com/org/repo")
	must(t, err)
	if f.Source != "https://github.com/org/repo" || f.Timestamp != "1970-01-01 00:00:00 UTC" {
		t.Errorf("footer = %+v", f)
	}
}
