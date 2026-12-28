package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/explain"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
)

// CompatTerraVision is the profile without corrections: exactly the graph that
// TerraVision makes, drawn by its rules (--compat).
const CompatTerraVision = "terravision"

// The environment variables for corrections.
const (
	compatVariable      = "GOCASSO_COMPAT"
	correctionsVariable = "GOCASSO_CORRECTIONS"
)

// Corrections is a set of corrections of TerraVision's mistakes, for
// Options.Steps.Corrections.
type Corrections = enrich.Corrections

// CorrectionsFrom returns the corrections that a user asks for: compat is a
// profile, "terravision" or "default", and settings are changes to it, such as
// "KW-03=on". Where compat is "", the environment decides, in the form of
// os.Environ: GOCASSO_COMPAT has a profile and GOCASSO_CORRECTIONS settings,
// separated by commas, which come before those given here. A compat that is
// given replaces both, so that it alone says what the result is.
func CorrectionsFrom(environ []string, compat string, settings []string) (Corrections, error) {
	if compat != "" {
		return parseCorrections(compat, settings)
	}
	profile := strings.TrimSpace(tfexec.Getenv(environ, compatVariable))
	set, err := parseCorrections(profile, nil)
	if err != nil {
		return set, fmt.Errorf("%s: %w", compatVariable, err)
	}
	_, fromEnv := CorrectionChoices(environ, "", nil)
	if _, err := parseCorrections(profile, fromEnv); err != nil {
		return set, fmt.Errorf("%s: %w", correctionsVariable, err)
	}
	return parseCorrections(profile, append(fromEnv, settings...))
}

// CorrectionChoices returns the profile and the changes to it that
// [CorrectionsFrom] reads, whether they are given or in the environment.
func CorrectionChoices(environ []string, compat string, settings []string) (profile string, all []string) {
	if compat != "" {
		return compat, settings
	}
	for _, s := range strings.Split(tfexec.Getenv(environ, correctionsVariable), ",") {
		if s = strings.TrimSpace(s); s != "" {
			all = append(all, s)
		}
	}
	return strings.TrimSpace(tfexec.Getenv(environ, compatVariable)), append(all, settings...)
}

// HasCorrectionVariables reports whether the environment chooses corrections.
func HasCorrectionVariables(environ []string) bool {
	profile, settings := CorrectionChoices(environ, "", nil)
	return profile != "" || len(settings) > 0
}

// exactWires is the correction of KW-74. It is not one of package enrich, because
// it is about which root modules are planned how, before there is a graph.
const exactWires enrich.Correction = 74

// parseCorrections is enrich.ParseCorrections with the correction of KW-74.
func parseCorrections(profile string, settings []string) (Corrections, error) {
	exact := !strings.EqualFold(profile, CompatTerraVision)
	var others []string
	for _, setting := range settings {
		name, value, given := strings.Cut(setting, "=")
		digits, _ := strings.CutPrefix(strings.ToUpper(strings.TrimSpace(name)), "KW")
		if strings.TrimLeft(strings.TrimPrefix(digits, "-"), "0") != "74" {
			others = append(others, setting)
			continue
		}
		switch value = strings.ToLower(strings.TrimSpace(value)); {
		case !given || value == "on":
			exact = true
		case value == "off":
			exact = false
		default:
			return Corrections{}, fmt.Errorf("%s: %q is neither on nor off", exactWires, value)
		}
	}
	set, err := enrich.ParseCorrections(profile, others...)
	if unknown := (*enrich.UnknownCorrectionError)(nil); errors.As(err, &unknown) {
		unknown.Known = append(unknown.Known, exactWires)
	}
	if err == nil && exact {
		set = set.With(exactWires)
	}
	return set, err
}

// ReferenceDrawing says whether to draw by TerraVision's rules, for
// RenderOptions.Reference: if the profile is [CompatTerraVision], which is found as
// in [CorrectionsFrom]. Single corrections are about the graph and change nothing
// here.
func ReferenceDrawing(environ []string, compat string) bool {
	if compat == "" {
		compat = strings.TrimSpace(tfexec.Getenv(environ, compatVariable))
	}
	return strings.EqualFold(compat, CompatTerraVision)
}

// CorrectionInfo describes a correction for people and scripts.
type CorrectionInfo struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
	// Default says whether it applies unless it is switched off.
	Default bool `json:"default"`
	// URL leads to the entry in DEVIATIONS.md that says what is wrong.
	URL string `json:"url"`
}

// deviations is the register of TerraVision's mistakes. Each entry has an
// anchor, such as #kw-10.
const deviations = "https://github.com/0xnyn/gocasso/blob/main/DEVIATIONS.md"

// ListCorrections returns all corrections, by ID.
func ListCorrections() []CorrectionInfo {
	all := append(enrich.AllCorrections(), enrich.CorrectionInfo{
		ID: exactWires, Summary: "links between Terragrunt units follow the inputs and outputs, and are not guessed from names",
	})
	slices.SortFunc(all, func(a, b enrich.CorrectionInfo) int { return cmp.Compare(a.ID, b.ID) })
	var list []CorrectionInfo
	for _, c := range all {
		id := c.ID.String()
		list = append(list, CorrectionInfo{
			ID: id, Summary: c.Summary, Default: !c.Optional, URL: deviations + "#" + strings.ToLower(id),
		})
	}
	return list
}

// CorrectionReport says which corrections were switched on in a run, and which
// of them decided something otherwise than TerraVision.
type CorrectionReport struct {
	Active  []string `json:"active"`
	Changed []string `json:"changed"`
}

func correctionReport(st *enrich.State) CorrectionReport {
	names := func(ids []enrich.Correction) []string {
		out := make([]string, len(ids)) // not nil, for JSON
		for i, id := range ids {
			out[i] = id.String()
		}
		return out
	}
	r := st.CorrectionReport()
	return CorrectionReport{Active: names(r.Active), Changed: names(r.Changed)}
}

// counterfactual is the finished graph of a run without one correction.
type counterfactual struct {
	id     enrich.Correction
	graph  *graph.Graph
	labels map[string]string
	// failed is set if there is no graph without the correction.
	failed error
}

// without runs the steps again on copies of the state from before them, each
// time without one of the corrections that decided something. What is different
// then is the work of that correction.
func without(ctx context.Context, before *enrich.State, changed []enrich.Correction, env enrich.Env, simplified bool) ([]counterfactual, error) {
	env.Warnings = nil // they were given the first time
	all := env.Options.Corrections
	var out []counterfactual
	for _, id := range changed {
		if !all.Has(id) {
			continue // of the base graph, which is not made again
		}
		st := before.Clone()
		env.Options.Corrections = all.Without(id)
		err := pipeline.Run(ctx, st, env)
		if err == nil && simplified {
			err = Simplify(st)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		out = append(out, counterfactual{id: id, graph: st.Graph, labels: labelsOf(st), failed: err})
	}
	return out, nil
}

// withoutInView is [without] for the corrections that decided something only when
// the finished graph was simplified: before is the state until then, and after
// what became of it.
func withoutInView(ctx context.Context, before, after *enrich.State, all Corrections) ([]counterfactual, error) {
	earlier := before.CorrectionReport().Changed
	var out []counterfactual
	for _, id := range after.CorrectionReport().Changed {
		if slices.Contains(earlier, id) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		st := before.Clone()
		st.UseCorrections(all.Without(id))
		err := Simplify(st)
		out = append(out, counterfactual{id: id, graph: st.Graph, labels: labelsOf(st), failed: err})
	}
	return out, nil
}

// labelsOf returns the labels that annotations and the simplified view give nodes.
func labelsOf(st *enrich.State) map[string]string {
	labels := map[string]string{}
	updates := st.Annotations.GetDict("update")
	for node := range updates.All() {
		if text, ok := updates.GetDict(node).GetStr("label"); ok {
			labels[node] = text
		}
	}
	return labels
}

// correctionsOf says what the corrections did to one node or link, a line each.
func correctionsOf(x explain.Explanation, report Report) []string {
	var lines []string
	now := report.graph
	for _, run := range report.without {
		var effect string
		switch {
		case run.failed != nil:
			effect = "without it there would be no diagram"
		case x.Edge != nil:
			effect = effectOnLink(*x.Edge, now, run.graph)
		default:
			effect = effectOnNode(x.Name, now, run.graph)
			label, was := report.labels[x.Name], run.labels[x.Name]
			if effect == "" && label != was && label != "" && was != "" {
				effect = fmt.Sprintf("without it its label would be %q", was)
			}
		}
		if effect != "" {
			lines = append(lines, fmt.Sprintf("%s, %s: %s", run.id, summaryOf(run.id), effect))
		}
	}
	return lines
}

func summaryOf(id enrich.Correction) string {
	for _, c := range enrich.AllCorrections() {
		if c.ID == id {
			return c.Summary
		}
	}
	return ""
}

// leftOut returns the links that there would be without one of the corrections.
func leftOut(report Report) []explain.Edge {
	var out []explain.Edge
	for _, run := range report.without {
		if run.failed != nil {
			continue
		}
		for from, targets := range run.graph.All() {
			for _, to := range targets.All() {
				if !report.graph.Get(from).Contains(to) {
					out = append(out, explain.Edge{From: from, To: to})
				}
			}
		}
	}
	return out
}

func effectOnLink(e explain.Edge, now, then *graph.Graph) string {
	has := func(g *graph.Graph, a, b string) bool { return g.Get(a).Contains(b) }
	back := func(g *graph.Graph) bool { return has(g, e.To, e.From) }
	switch is, was := has(now, e.From, e.To), has(then, e.From, e.To); {
	case is && !was:
		return "without it this link would not be there"
	case !is && was:
		return "without it this link would be there"
	case is && back(then) && !back(now):
		return "without it there would also be a link back"
	case is && back(now) && !back(then):
		return "without it there would be no link back"
	}
	return ""
}

func effectOnNode(name string, now, then *graph.Graph) string {
	switch is, was := now.Has(name), then.Has(name); {
	case is && !was:
		return "without it this node would not be there"
	case !is && was:
		return "without it this node would be there"
	}
	links := func(g *graph.Graph) []string {
		var out []string
		for from, targets := range g.All() {
			for _, to := range targets.All() {
				if from == name || to == name {
					out = append(out, explain.Edge{From: from, To: to}.String())
				}
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	mine, others := links(now), links(then)
	only := func(a, b []string) []string {
		return slices.DeleteFunc(slices.Clone(a), func(l string) bool { return slices.Contains(b, l) })
	}
	const limit = 5
	list := func(l []string) string {
		if len(l) > limit {
			return fmt.Sprintf("%s and %d more", strings.Join(l[:limit], ", "), len(l)-limit)
		}
		return strings.Join(l, ", ")
	}
	var parts []string
	if more := only(others, mine); len(more) > 0 {
		parts = append(parts, "also "+list(more))
	}
	if less := only(mine, others); len(less) > 0 {
		parts = append(parts, "no "+list(less))
	}
	if len(parts) == 0 {
		return ""
	}
	return "without it there would be " + strings.Join(parts, ", and ")
}
