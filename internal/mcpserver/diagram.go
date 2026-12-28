package mcpserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/validate"
	"github.com/0xnyn/gocasso/internal/version"
)

// defaultTitle is the heading of a diagram without a title.
const defaultTitle = "Cloud Architecture Diagram"

// defaultName is the name of the output if none is asked for.
const defaultName = "architecture"

// terraformArgs are the arguments of every tool that takes a source.
type terraformArgs struct {
	Source     string   `json:"source"`
	Varfile    []string `json:"varfile"`
	Workspace  string   `json:"workspace"`
	Annotate   string   `json:"annotate"`
	Planfile   string   `json:"planfile"`
	Graphfile  string   `json:"graphfile"`
	Upgrade    bool     `json:"upgrade"`
	Simplified bool     `json:"simplified"`
	Mockcreds  bool     `json:"mockcreds"`
	// Redact is as --redact.
	Redact string `json:"redact"`
	// Compat and Corrections are as --compat and --correction.
	Compat      string   `json:"compat"`
	Corrections []string `json:"corrections"`
	// Stack, StackPlans, StackMap and GroupBy are as --stack and so on.
	Stack      string `json:"stack"`
	StackPlans string `json:"stack_plans"`
	StackMap   string `json:"stack_map"`
	GroupBy    string `json:"group_by"`
}

// origin is what the diagram is made of.
func (a terraformArgs) origin() string { return cmp.Or(strings.TrimSpace(a.Stack), a.Source) }

// lookArgs are the arguments for the look of a diagram.
type lookArgs struct {
	Fontsize         int    `json:"fontsize"`
	Iconsize         int    `json:"iconsize"`
	Title            string `json:"title"`
	UseTFNames       bool   `json:"use_tf_names"`
	UseResourceNames bool   `json:"use_resource_names"`
}

func (a lookArgs) names() engine.Names {
	switch {
	case a.UseTFNames:
		return engine.AddressNames
	case a.UseResourceNames:
		return engine.ResourceNames
	}
	return engine.PrettyNames
}

// extraArgs are the arguments that come on top of a graph. They are read apart
// from the others, because their order counts.
type extraArgs struct {
	flows      graph.Value
	labels     *graph.Dict // in the form of a connect section
	attributes *graph.Dict
}

type outputArgs struct {
	Format  string `json:"format"`
	Outfile string `json:"outfile"`
	Preview bool   `json:"preview"`
}

type renderGraphArgs struct {
	outputArgs
	lookArgs
	// Read from the raw arguments, see extraArgs.
	Graph      any `json:"graph"`
	Flows      any `json:"flows"`
	EdgeLabels any `json:"edge_labels"`
	Attributes any `json:"attributes"`
}

type generateDiagramArgs struct {
	terraformArgs
	outputArgs
	lookArgs
	Detail     string `json:"detail"`
	Flows      any    `json:"flows"`
	EdgeLabels any    `json:"edge_labels"`
}

// inDetail leaves out of a compiled source what the detail argument says. The
// simplified argument has been followed already.
func inDetail(st *enrich.State, a terraformArgs, detail string) (*enrich.State, error) {
	if a.Simplified && (detail == "" || detail == engine.DefaultDetail || detail == "standard") {
		return st, nil
	}
	return engine.View(st, detail)
}

// readExtras checks flows, edge_labels and attributes before any work is done.
func readExtras(args *graph.Dict) (extraArgs, error) {
	var x extraArgs
	get := func(name string) graph.Value {
		v := args.Get(name)
		if !graph.Truthy(v) {
			return nil // {} means none, as in TerraVision
		}
		return graph.RenameNodes(v, graph.InternalName)
	}
	if x.flows = get("flows"); x.flows != nil {
		if err := annot.CheckFlows(x.flows); err != nil {
			return x, err
		}
	}
	if labels := get("edge_labels"); labels != nil {
		connect, err := annot.EdgeLabelsToConnect(labels)
		if err != nil {
			return x, err
		}
		x.labels = connect
	}
	if attributes := get("attributes"); attributes != nil {
		if err := annot.CheckAttributeUpdates(attributes, "attributes"); err != nil {
			return x, err
		}
		x.attributes, _ = attributes.(*graph.Dict)
	}
	return x, nil
}

func (x extraArgs) any() bool { return x.flows != nil || x.labels != nil || x.attributes != nil }

// apply adds the title and the extras to a state, over what an annotation file
// says. They become part of its annotations, for the file that draws the same
// diagram again.
func (x extraArgs) apply(st *enrich.State, title string, warn func(string)) error {
	if st.Annotations == nil {
		st.Annotations = &graph.Dict{}
	}
	if title != "" {
		st.Annotations.Set("title", graph.Str(title))
	}
	if x.flows != nil {
		found, err := annot.FlowWarnings(x.flows, st.Graph)
		if err != nil {
			return err
		}
		each(found, warn)
		merged := section(st.Annotations, "flows")
		for name, flow := range x.flows.(*graph.Dict).All() { // CheckFlows has seen it
			merged.Set(name, flow)
		}
	}
	if x.labels != nil {
		found, err := annot.ApplyEdgeLabels(st, x.labels)
		if err != nil {
			return err
		}
		each(found, warn)
		saved := section(st.Annotations, "connect")
		for from, v := range x.labels.All() {
			saved.Set(from, withoutLabelled(v, saved.Get(from)))
		}
	}
	if x.attributes != nil {
		found, err := annot.ApplyAttributeUpdates(st, x.attributes)
		if err != nil {
			return err
		}
		each(found, warn)
		saved := section(st.Annotations, "update")
		for node, v := range x.attributes.All() {
			attrs := section(saved, node)
			for name, value := range v.(*graph.Dict).All() { // CheckAttributeUpdates has seen it
				attrs.Set(name, value)
			}
		}
	}
	return nil
}

func each(messages []string, warn func(string)) {
	for _, m := range messages {
		warn(m)
	}
}

// section returns a dictionary in another, and puts one there if necessary.
func section(d *graph.Dict, key string) *graph.Dict {
	if s := d.GetDict(key); s != nil {
		return s
	}
	s := &graph.Dict{}
	d.Set(key, s)
	return s
}

// withoutLabelled returns the new labels of a node's arrows, followed by the old
// ones for other targets.
func withoutLabelled(labels, old graph.Value) *graph.List {
	out := graph.NewList()
	ours := map[string]bool{}
	if l, ok := labels.(*graph.List); ok {
		for _, entry := range l.Items {
			out.Append(entry)
			if d, ok := entry.(*graph.Dict); ok {
				for _, to := range d.Keys() {
					ours[to] = true
				}
			}
		}
	}
	entries := []graph.Value{old}
	if l, ok := old.(*graph.List); ok {
		entries = l.Items
	} else if old == nil {
		entries = nil
	}
	for _, entry := range entries {
		if d, ok := entry.(*graph.Dict); ok && slices.ContainsFunc(d.Keys(), func(to string) bool { return ours[to] }) {
			continue
		}
		out.Append(entry)
	}
	return out
}

// annotationFile is the file for --annotate that draws the same diagram again.
func annotationFile(st *enrich.State) []byte {
	kept := &graph.Dict{}
	kept.Set("format", graph.Str("0.3"))
	for key, v := range st.Annotations.All() {
		if key != "format" && slices.Contains(annot.GraphAnnotationKeys(), key) {
			kept.Set(key, v)
		}
	}
	public, _ := graph.RenameNodes(kept, graph.PublicName).(*graph.Dict)
	return engine.SignAnnotations(encodeYAML(public))
}

// drawable returns the formats a diagram can be asked for.
func (s *Server) drawable() []string {
	return slices.DeleteFunc(slices.Clone(s.formats()), func(f string) bool { return f == "html" })
}

// standard returns the formats that are always written, as far as this build has
// them: one to look at, one to embed and one to edit.
func (s *Server) standard() []string {
	have := s.formats()
	return slices.DeleteFunc([]string{"png", "svg", "drawio"}, func(f string) bool { return !slices.Contains(have, f) })
}

// output holds the checked arguments for the files of a diagram.
type output struct {
	name    string
	replace bool // an earlier diagram with this name
	format  string
}

func (s *Server) checkOutput(a outputArgs, args *graph.Dict) (output, error) {
	out := output{format: strings.ToLower(strings.TrimSpace(a.Format)), replace: args.Has("outfile")}
	if out.format == "" {
		out.format = "png"
	}
	if have := s.drawable(); !slices.Contains(have, out.format) {
		return out, fmt.Errorf("Unsupported format '%s'. Supported: %s", a.Format, strings.Join(have, ", ")) //nolint:staticcheck // TerraVision's text
	}
	var err error
	out.name, err = baseName(a.Outfile)
	return out, err
}

// credentials matches the user and password in a URL, which are not for a
// diagram.
var credentials = regexp.MustCompile(`://[^/@]+@`)

func (s *Server) footer(source string) (engine.Footer, error) {
	timestamp, err := engine.Timestamp(s.environment("SOURCE_DATE_EPOCH"), s.now())
	return engine.Footer{
		Generator: "Machine generated using gocasso " + version.Get().Version, Timestamp: timestamp,
		Source: credentials.ReplaceAllString(source, "://"),
	}, err
}

func (s *Server) renderGraph(ctx context.Context, req *mcp.CallToolRequest, in renderGraphArgs) (*mcp.CallToolResult, any, error) {
	args := decodeArguments(req)
	written, report, err := checkGraph(args.Get("graph"), repeatedNodes(ctx), engine.OptionsFrom(s.cfg.Environ, "").Limits)
	if err != nil {
		return nil, nil, err
	}
	extras, err := readExtras(args)
	if err != nil {
		return nil, nil, err
	}
	out, err := s.checkOutput(in.outputArgs, args)
	if err != nil {
		return nil, nil, err
	}
	d := drawing{
		out: out, look: in.lookArgs, extras: extras, preview: in.Preview, design: true,
		graph: graph.EncodeJSON(written, graph.JSONFormat{Indent: 2, Unicode: true}),
	}
	var result diagramResult
	var picture []byte
	warnings, err := s.do(ctx, req, func(ctx context.Context, j job) (err error) {
		each(report.Warnings, j.warn)
		c, err := s.store.claim(out.name, d.endings(s), out.replace, "")
		if err != nil {
			return err
		}
		defer c.release()
		j.say("Reading the graph")
		st, err := s.compileGraph(ctx, d.graph, j.warn)
		if err != nil {
			return err
		}
		// The name alone, so that a diagram does not show the user's folders.
		result, picture, err = d.draw(ctx, j, st, c, c.base+graphEnding)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	result.GraphPath = result.Files.get("graph")
	result.NodeCount, result.EdgeCount = &report.Nodes, &report.Edges
	return s.answer(req, result, warnings, picture)
}

// checkGraph checks the graph argument, and returns it without repeated targets.
// The limits come first: until then nothing takes more than time and memory in
// proportion to the message.
func checkGraph(v graph.Value, repeated []graph.RepeatedKey, limits graph.Limits) (*graph.Dict, validate.Report, error) {
	d, ok := v.(*graph.Dict)
	if !ok || d.Len() == 0 {
		return nil, validate.Report{}, errors.New("graph must be a non-empty JSON object mapping node addresses to lists of connected node addresses")
	}
	if err := limits.CheckValue(d); err != nil {
		return nil, validate.Report{}, graph.Named("the graph", err)
	}
	if errs := validate.Repeated(repeated); len(errs) > 0 {
		return nil, validate.Report{Errors: errs}, fmt.Errorf("the graph cannot be drawn:\n%s", strings.Join(errs, "\n"))
	}
	written := &graph.Dict{}
	for node, targets := range d.All() {
		if l, ok := targets.(*graph.List); ok {
			once := graph.NewSet(l.Items...)
			targets = graph.NewList(once.Items()...)
		}
		written.Set(node, targets)
	}
	report := validate.Graph(written)
	if !report.OK() {
		return nil, report, fmt.Errorf("the graph cannot be drawn:\n%s", strings.Join(report.Errors, "\n"))
	}
	return written, report, nil
}

// compileGraph hands a graph to the engine, which reads files.
func (s *Server) compileGraph(ctx context.Context, data []byte, warn func(string)) (*enrich.State, error) {
	dir, err := os.MkdirTemp("", "gocasso-mcp-")
	if err != nil {
		return nil, fmt.Errorf("temporary folder: %w", err)
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "graph"+graphEnding)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return nil, fmt.Errorf("temporary file: %w", err)
	}
	st, r, err := engine.Compile(ctx, engine.Input{Source: file}, engine.OptionsFrom(s.cfg.Environ, s.paths.launch))
	for _, w := range r.Warnings {
		warn(w.Message)
	}
	return st, err
}

func (s *Server) generateDiagram(ctx context.Context, req *mcp.CallToolRequest, in generateDiagramArgs) (*mcp.CallToolResult, any, error) {
	args := decodeArguments(req)
	extras, err := readExtras(args)
	if err != nil {
		return nil, nil, err
	}
	out, err := s.checkOutput(in.outputArgs, args)
	if err != nil {
		return nil, nil, err
	}
	if err := engine.CheckDetail(in.Detail); err != nil {
		return nil, nil, err
	}
	d := drawing{
		out: out, look: in.lookArgs, extras: extras, preview: in.Preview,
		simplified: in.Simplified || in.Detail != "" && in.Detail != engine.DefaultDetail,
		reference:  engine.ReferenceDrawing(s.cfg.Environ, in.Compat),
		annotate:   s.paths.file(in.Annotate),
		detail:     in.Detail,
	}
	if d.detail == engine.DefaultDetail {
		d.detail = ""
	}
	if in.Simplified && d.detail == "" {
		d.detail = "standard"
	}
	var result diagramResult
	var picture []byte
	warnings, err := s.do(ctx, req, func(ctx context.Context, j job) (err error) {
		st, report, err := s.compile(ctx, j, in.terraformArgs)
		if err != nil {
			return err
		}
		provider, err := providerOf(st)
		if err != nil {
			return err
		}
		d.graph, d.corrections = graph.ExportJSON(enrich.Exported(st), provider), &report.Corrections
		if st, err = inDetail(st, in.terraformArgs, in.Detail); err != nil {
			return err
		}
		d.design, d.mock = report.Kind == engine.KindGraph, report.MockCreds
		d.units = report.Units
		c, err := s.store.claim(outputName(out.name, report.Kind, provider), d.endings(s), out.replace, s.paths.source(in.origin()))
		if err != nil {
			return err
		}
		defer c.release()
		result, picture, err = d.draw(ctx, j, st, c, in.origin())
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return s.answer(req, result, warnings, picture)
}

// outputName adds the provider to the name of a diagram made from Terraform.
func outputName(name string, kind engine.Kind, provider graph.Provider) string {
	if suffix := "-" + string(provider); kind != engine.KindGraph && !strings.HasSuffix(name, suffix) {
		return name + suffix
	}
	return name
}

func providerOf(st *enrich.State) (graph.Provider, error) {
	if p := st.Provider(); p != "" {
		return graph.Provider(p), nil
	}
	return graph.ProviderOfGraph(st.Graph)
}

// drawing is a diagram that is about to be drawn.
type drawing struct {
	out        output
	look       lookArgs
	extras     extraArgs
	preview    bool
	simplified bool
	design     bool // made from a graph, not from Terraform
	mock       bool // planned with placeholder credentials
	reference  bool // drawn by TerraVision's rules
	units      *engine.Units
	annotate   string // the annotation file that was read, or ""
	detail     string // the level of detail, or "" for everything
	graph      []byte // the .tvg.json file
	// corrections is nil for a graph that was passed, which is drawn as written.
	corrections *engine.CorrectionReport
}

func (d drawing) formats(s *Server) []string {
	formats := s.standard()
	if !slices.Contains(formats, d.out.format) {
		formats = append(formats, d.out.format)
	}
	return formats
}

func (d drawing) endings(s *Server) []string {
	list := []string{graphEnding}
	if d.extras.any() {
		list = append(list, annotationsEnding)
	}
	for _, f := range d.formats(s) {
		list = append(list, "."+f)
	}
	return list
}

// draw lays the diagram out once, draws it in every format and writes the files.
func (d drawing) draw(ctx context.Context, j job, st *enrich.State, c *claim, source string) (diagramResult, []byte, error) {
	s := j.s
	var none diagramResult
	if err := d.extras.apply(st, d.look.Title, j.warn); err != nil {
		return none, nil, err
	}
	footer, err := s.footer(source)
	if err != nil {
		return none, nil, err
	}
	formats := d.formats(s)
	settings := map[string]string{} // for gocasso draw --update
	if d.detail != "" {
		settings["detail"] = d.detail
	}
	if d.extras.any() {
		settings["annotate"] = c.base + annotationsEnding
	} else if d.annotate != "" {
		settings["annotate"] = engine.RecordedFile(d.annotate, s.paths.launch)
	}
	j.say("Drawing")
	drawn, err := engine.Render(ctx, st, engine.RenderOptions{
		Formats: formats, FontSize: d.look.Fontsize, IconSize: d.look.Iconsize, Names: d.look.names(),
		Footer: footer, Warn: j.warn, Reference: d.reference, Units: d.units,
		DrawIO: &engine.DrawIOOptions{Settings: settings, Source: engine.SourceID(source, s.paths.launch)},
	})
	if err != nil {
		return none, nil, err
	}
	var picture []byte
	if d.preview {
		if picture, err = previewOf(ctx, drawn.Files); err != nil {
			if ctx.Err() != nil {
				return none, nil, ctx.Err()
			}
			j.warn("There is no preview image: " + err.Error() + ". Look at the saved files instead.")
		}
	}

	j.say("Saving")
	content := map[string][]byte{}
	result := diagramResult{Format: d.out.format, Title: titleOf(st), Corrections: d.corrections, Path: s.store.path(c.base + "." + d.out.format)}
	for _, f := range formats {
		content["."+f] = drawn.Files[f]
		result.Files.add(f, s.store.path(c.base+"."+f))
	}
	if c.keep == "" {
		content[graphEnding] = d.graph
	}
	result.Files.add("graph", s.store.path(c.base+graphEnding))
	if d.extras.any() {
		content[annotationsEnding] = annotationFile(st)
		result.Files.add("annotations", s.store.path(c.base+annotationsEnding))
	}
	if err := ctx.Err(); err != nil {
		return none, nil, err // nothing is written for a cancelled call
	}
	if err := c.write(content); err != nil {
		return none, nil, err
	}
	if !d.extras.any() {
		if w := c.dropAnnotations(c.keep == "", d.annotate); w != "" {
			j.warn(w)
		}
	}

	provider, err := providerOf(st)
	if err != nil {
		return none, nil, err
	}
	result.Provider = string(provider)
	count := 0
	for _, box := range drawn.Scene.Boxes {
		if box.Class == "" { // a node, not a container
			count++
		}
	}
	result.NextStep = nextStep(d.extras.flows != nil, d.extras.labels != nil, d.design, slices.Contains(s.formats(), "html"))
	if !d.simplified && count > rules.Common().Tables.SimplifyTipOver {
		result.NextStep += simplifyTip(count, d.design)
	}
	if d.mock {
		result.NextStep = "The plan was made with placeholder credentials, so nothing in the diagram was read from the cloud; tell the user. " + result.NextStep
	}
	if c.skipped && d.out.replace {
		result.NextStep = fmt.Sprintf("The files are named %s, because files with the name asked for exist that gocasso did not "+
			"make or that were edited since; tell the user. ", c.base) + result.NextStep
	}
	return result, picture, nil
}

// previewOf makes the picture for the result from the PNG.
func previewOf(ctx context.Context, files map[string][]byte) ([]byte, error) {
	data, ok := files["png"]
	if !ok {
		return nil, errors.New("this build cannot write PNG")
	}
	return preview(ctx, data)
}

func titleOf(st *enrich.State) string {
	if title := graph.PyStr(st.Annotations.Get("title")); st.Annotations.Has("title") && strings.TrimSpace(title) != "" {
		return title
	}
	return defaultTitle
}

// answer packs a diagram as text, picture and structured data.
func (s *Server) answer(req *mcp.CallToolRequest, result diagramResult, warnings []string, picture []byte) (*mcp.CallToolResult, any, error) {
	result.Warnings = unique(warnings)
	result.Display = displayNoView
	if showsView(req.ClientCapabilities()) {
		result.Display = displayInApp
	}
	text, err := textOf(result, "  ")
	if err != nil {
		return nil, nil, err
	}
	content := []mcp.Content{text}
	if picture != nil {
		content = append(content, &mcp.ImageContent{Data: picture, MIMEType: "image/png"})
	}
	return &mcp.CallToolResult{Content: content}, result, nil
}

func unique(messages []string) []string {
	var out []string
	for _, m := range messages {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}
