package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// compile hands the source to the engine.
func (s *Server) compile(ctx context.Context, j job, a terraformArgs) (*enrich.State, engine.Report, error) {
	var report engine.Report
	if strings.TrimSpace(a.origin()) == "" {
		return nil, report, fmt.Errorf("source must name a Terraform folder, a Git URL or a graph file")
	}
	in := engine.Input{
		Source: s.paths.source(a.Source), PlanFile: s.paths.file(a.Planfile), GraphFile: s.paths.file(a.Graphfile),
		Stack: s.paths.file(strings.TrimSpace(a.Stack)), StackPlans: s.paths.file(a.StackPlans), StackMap: s.paths.file(a.StackMap),
	}
	if err := engine.CheckGroupBy(a.GroupBy); err != nil {
		return nil, report, err
	}
	corrections, err := engine.CorrectionsFrom(s.cfg.Environ, a.Compat, a.Corrections)
	if err != nil {
		return nil, report, err
	}
	mode, err := engine.ParseRedact(a.Redact)
	if err != nil {
		return nil, report, err
	}
	opt := engine.OptionsFrom(s.cfg.Environ, s.paths.launch)
	if mode == engine.RedactStrict || s.cfg.Redact == engine.RedactStrict { // else a gocasso.yml can still ask for it
		opt.Redact = engine.RedactStrict
	}
	opt.Steps.Corrections = corrections
	opt.Annotations, opt.Simplified = s.paths.file(a.Annotate), a.Simplified
	opt.Timeout = 0 // the limit of the whole call applies
	opt.Ingest.Workspace, opt.Ingest.Upgrade, opt.Ingest.MockCreds = a.Workspace, a.Upgrade, a.Mockcreds
	opt.Ingest.Progress, opt.GroupBy = j.say, a.GroupBy
	for _, file := range a.Varfile {
		opt.Ingest.VarFiles = append(opt.Ingest.VarFiles, s.paths.file(file))
	}
	j.say("Reading " + filepath.Base(a.origin()))
	st, report, err := engine.Compile(ctx, in, opt)
	each(report.Messages(false), j.warn)
	return st, report, err
}

type architectureArgs struct {
	terraformArgs
	ServicesOnly bool `json:"services_only"`
}

type servicesResult struct {
	Services    []string                `json:"services"`
	Count       int                     `json:"count"`
	Provider    string                  `json:"provider"`
	Corrections engine.CorrectionReport `json:"corrections"`
	Warnings    []string                `json:"warnings,omitempty"`
}

type graphResult struct {
	GraphDict   json.RawMessage         `json:"graphdict"`
	NodeCount   int                     `json:"node_count"`
	EdgeCount   int                     `json:"edge_count"`
	Provider    string                  `json:"provider"`
	Corrections engine.CorrectionReport `json:"corrections"`
	Warnings    []string                `json:"warnings,omitempty"`
}

func (s *Server) architectureGraph(ctx context.Context, req *mcp.CallToolRequest, in architectureArgs) (*mcp.CallToolResult, any, error) {
	var st *enrich.State
	var report engine.Report
	warnings, err := s.do(ctx, req, func(ctx context.Context, j job) (err error) {
		st, report, err = s.compile(ctx, j, in.terraformArgs)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	provider, err := providerOf(st)
	if err != nil {
		return nil, nil, err
	}
	if in.ServicesOnly {
		services := graph.UniqueServices(enrich.Exported(st).Keys())
		return packed(servicesResult{
			Services: services, Count: len(services), Provider: string(provider), Corrections: report.Corrections, Warnings: unique(warnings),
		})
	}
	exported := graph.Export(enrich.Exported(st), provider) // what the graph command writes
	return packed(graphResult{
		GraphDict: graph.EncodeJSON(exported.ToValue(), graph.JSONFormat{Compact: true, SortKeys: true, Unicode: true}),
		NodeCount: exported.Len(), EdgeCount: exported.EdgeCount(),
		Provider: string(provider), Corrections: report.Corrections, Warnings: unique(warnings),
	})
}

// packed is a result without a picture, as compact JSON: a model reads it.
func packed(v any) (*mcp.CallToolResult, any, error) {
	text, err := textOf(v, "")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{text}}, v, nil
}

type htmlArgs struct {
	terraformArgs
	lookArgs
	Detail    string `json:"detail"`
	Outfile   string `json:"outfile"`
	Statefile string `json:"statefile"`
	Security  string `json:"security"`
}

type htmlResult struct {
	Path     string   `json:"path"`
	Provider string   `json:"provider"`
	Messages []string `json:"messages,omitempty"`
	NextStep string   `json:"next_step"`

	Corrections engine.CorrectionReport `json:"corrections"`
}

func (s *Server) interactiveHTML(ctx context.Context, req *mcp.CallToolRequest, in htmlArgs) (*mcp.CallToolResult, any, error) {
	name, err := baseName(in.Outfile)
	if err != nil {
		return nil, nil, err
	}
	if in.Security != "" {
		if err := engine.CheckSecurity(in.Security); err != nil {
			return nil, nil, err
		}
	}
	if err := engine.CheckDetail(in.Detail); err != nil {
		return nil, nil, err
	}
	result := htmlResult{NextStep: pageNextStep(in.Statefile != "", in.Security != "")}
	warnings, err := s.do(ctx, req, func(ctx context.Context, j job) error {
		st, report, err := s.compile(ctx, j, in.terraformArgs)
		if err != nil {
			return err
		}
		provider, err := providerOf(st)
		if err != nil {
			return err
		}
		if st, err = inDetail(st, in.terraformArgs, in.Detail); err != nil {
			return err
		}
		if err := (extraArgs{}).apply(st, in.Title, j.warn); err != nil {
			return err
		}
		if in.Security != "" {
			j.say("Running the security scanner")
		}
		page, notes, err := engine.NewPage(ctx, st, engine.PageOptions{
			StateFile: s.paths.file(in.Statefile), Security: in.Security, WorkDir: s.paths.launch,
		})
		if err != nil {
			return err
		}
		each(notes, j.warn)
		c, err := s.store.claim(outputName(name, report.Kind, provider), []string{".html"}, decodeArguments(req).Has("outfile"), "")
		if err != nil {
			return err
		}
		defer c.release()
		footer, err := s.footer(in.origin())
		if err != nil {
			return err
		}
		j.say("Drawing")
		drawn, err := engine.Render(ctx, st, engine.RenderOptions{
			Formats: []string{"html"}, FontSize: in.Fontsize, IconSize: in.Iconsize, Names: in.names(),
			Footer: footer, Warn: j.warn, Page: page, Units: report.Units, Reference: engine.ReferenceDrawing(s.cfg.Environ, in.Compat),
		})
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		result.Corrections = report.Corrections
		result.Path, result.Provider = s.store.path(c.base+".html"), string(provider)
		if err := c.write(map[string][]byte{".html": drawn.Files["html"]}); err != nil {
			return err
		}
		if w := c.dropAnnotations(false, s.paths.file(in.Annotate)); w != "" {
			j.warn(w)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	result.Messages = slices.Clone(unique(warnings))
	return packed(result)
}
