package overlay

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// The parts of SARIF 2.1.0 that are read here; see
// https://docs.oasis-open.org/sarif/sarif/v2.1.0/sarif-v2.1.0.html.
type (
	sarifText struct {
		Text      string   `json:"text"`
		ID        string   `json:"id"`
		Arguments []string `json:"arguments"`
	}
	sarifRule struct {
		ID       string               `json:"id"`
		Name     string               `json:"name"`
		Short    sarifText            `json:"shortDescription"`
		Full     sarifText            `json:"fullDescription"`
		HelpURI  string               `json:"helpUri"`
		Messages map[string]sarifText `json:"messageStrings"`
		Default  struct {
			Level string `json:"level"`
		} `json:"defaultConfiguration"`
		Properties map[string]any `json:"properties"`
	}
	sarifComponent struct {
		Name  string      `json:"name"`
		Rules []sarifRule `json:"rules"`
	}
	sarifLocation struct {
		Physical struct {
			Artifact struct {
				URI   string `json:"uri"`
				Index *int   `json:"index"`
			} `json:"artifactLocation"`
			Region struct {
				StartLine int `json:"startLine"`
			} `json:"region"`
		} `json:"physicalLocation"`
		Logical []struct {
			Name      string `json:"name"`
			Qualified string `json:"fullyQualifiedName"`
		} `json:"logicalLocations"`
		Properties map[string]any `json:"properties"`
	}
	sarifResult struct {
		RuleID    string `json:"ruleId"`
		RuleIndex *int   `json:"ruleIndex"`
		Rule      struct {
			ID        string `json:"id"`
			Index     *int   `json:"index"`
			Component struct {
				Index *int `json:"index"`
			} `json:"toolComponent"`
		} `json:"rule"`
		Kind         string          `json:"kind"`
		Level        string          `json:"level"`
		Baseline     string          `json:"baselineState"`
		Message      sarifText       `json:"message"`
		Locations    []sarifLocation `json:"locations"`
		Suppressions []struct {
			Status string `json:"status"`
		} `json:"suppressions"`
		Properties map[string]any `json:"properties"`
	}
	sarifRun struct {
		Tool struct {
			Driver     sarifComponent   `json:"driver"`
			Extensions []sarifComponent `json:"extensions"`
		} `json:"tool"`
		Artifacts []struct {
			Location struct {
				URI string `json:"uri"`
			} `json:"location"`
		} `json:"artifacts"`
		Results []sarifResult `json:"results"`
	}
)

func parseSARIF(data []byte, locate Locator) (tool string, list []finding, err error) {
	var log struct {
		Runs []sarifRun `json:"runs"`
	}
	if err := json.Unmarshal(data, &log); err != nil {
		return "", nil, notThe("SARIF", err)
	}
	var tools []string
	for _, run := range log.Runs {
		if n := run.Tool.Driver.Name; n != "" {
			tools = append(tools, n)
		}
		for _, res := range run.Results {
			if res.Kind != "" && res.Kind != "fail" && res.Kind != "open" && res.Kind != "review" ||
				res.Baseline == "absent" || res.suppressed() {
				continue
			}
			list = append(list, run.findings(res, locate)...)
		}
	}
	return cmp.Or(strings.Join(tools, ", "), "SARIF"), list, nil
}

// suppressed reports whether someone decided to accept the result. Without a
// status a suppression counts as accepted.
func (r sarifResult) suppressed() bool {
	accepted := false
	for _, s := range r.Suppressions {
		if s.Status == "rejected" || s.Status == "underReview" {
			return false
		}
		accepted = true
	}
	return accepted
}

// rule finds the description of the rule of a result, which may be empty.
func (run sarifRun) rule(r sarifResult) sarifRule {
	rules := run.Tool.Driver.Rules
	if i := r.Rule.Component.Index; i != nil && *i >= 0 && *i < len(run.Tool.Extensions) {
		rules = run.Tool.Extensions[*i].Rules
	}
	index := r.RuleIndex
	if index == nil {
		index = r.Rule.Index
	}
	if index != nil && *index >= 0 && *index < len(rules) {
		return rules[*index]
	}
	id := cmp.Or(r.RuleID, r.Rule.ID)
	components := append([]sarifComponent{run.Tool.Driver}, run.Tool.Extensions...)
	// "CA1000/1" is a variant of the rule "CA1000".
	base, _, _ := strings.Cut(id, "/")
	for _, want := range []string{id, base} {
		for _, c := range components {
			for _, rule := range c.Rules {
				if rule.ID == want && want != "" {
					return rule
				}
			}
		}
	}
	return sarifRule{ID: id}
}

func (run sarifRun) findings(r sarifResult, locate Locator) []finding {
	rule := run.rule(r)
	title := cmp.Or(rule.Short.Text, rule.Name, rule.Full.Text)
	message := strings.TrimSpace(r.message(rule))
	switch {
	case title == "":
		title = message
	case message != "" && !strings.Contains(message, "\n") && !strings.Contains(title, message):
		title = strings.TrimRight(title, ".:") + ": " + message
	}
	row := Row{Label: cmp.Or(r.RuleID, r.Rule.ID, rule.ID), Text: title, Severity: run.severity(r, rule), Link: rule.HelpURI}
	var out []finding
	for _, loc := range r.Locations {
		f := finding{row: row, match: ByResource}
		uri := loc.Physical.Artifact.URI
		if i := loc.Physical.Artifact.Index; uri == "" && i != nil && *i >= 0 && *i < len(run.Artifacts) {
			uri = run.Artifacts[*i].Location.URI
		}
		file, line := filePath(uri), loc.Physical.Region.StartLine
		f.row.Where = sourcePlace(file, line)
		names := []string{property(loc.Properties), property(r.Properties)}
		for _, l := range loc.Logical {
			names = append(names, l.Qualified, l.Name)
		}
		for _, n := range names {
			if f.address = addressIn(n); f.address != "" {
				break
			}
		}
		if f.address == "" && locate != nil && isSource(file) {
			f.address, f.match, _ = locate(file, line)
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		f := finding{row: row, match: ByResource}
		f.address = addressIn(property(r.Properties))
		out = append(out, f)
	}
	return out
}

// property returns the address that some tools add to a result.
func property(p map[string]any) string {
	for _, key := range []string{"resource_address", "resourceAddress", "address", "resource"} {
		if s, ok := p[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

var argument = regexp.MustCompile(`\{(\d+)\}`)

func (r sarifResult) message(rule sarifRule) string {
	text := r.Message.Text
	if text == "" {
		text = rule.Messages[r.Message.ID].Text
	}
	return argument.ReplaceAllStringFunc(text, func(m string) string {
		if i, err := strconv.Atoi(m[1 : len(m)-1]); err == nil && i < len(r.Message.Arguments) {
			return r.Message.Arguments[i]
		}
		return m
	})
}

// severity prefers the score that GitHub defined, security-severity, then a
// severity by name, then the level.
//
// Checkov gives every finding the level "error" if it has no severity for it,
// which it only has with a Prisma Cloud API key. That says nothing, as the same
// finding in its JSON does not.
func (run sarifRun) severity(r sarifResult, rule sarifRule) Severity {
	for _, p := range []map[string]any{r.Properties, rule.Properties} {
		score := -1.0
		switch v := p["security-severity"].(type) {
		case string:
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				score = f
			}
		case float64:
			score = v
		}
		switch {
		case score >= 9:
			return Critical
		case score >= 7:
			return High
		case score >= 4:
			return Medium
		case score > 0:
			return Low
		}
		if s, ok := p["severity"].(string); ok {
			if sev := ParseSeverity(s); sev != Unrated {
				return sev
			}
		}
	}
	level := cmp.Or(r.Level, rule.Default.Level, "warning")
	if level == "none" || level == "error" && strings.EqualFold(run.Tool.Driver.Name, "checkov") {
		return Unrated
	}
	return ParseSeverity(level)
}

// snykName is how some tools write a resource: resource.aws_s3_bucket[logs].acl
var snykName = regexp.MustCompile(`^((?:module\..*\.)?)(?:resource\.)?([a-z0-9]+_[a-z0-9_]+)\[([A-Za-z0-9_-]+)\]`)

// addressIn finds a Terraform address at the start of a name; attributes may
// follow it. It returns "" if there is none.
func addressIn(name string) string {
	name = strings.TrimSpace(name)
	if m := snykName.FindStringSubmatch(name); m != nil {
		name = m[1] + m[2] + "." + m[3]
	}
	name = strings.TrimPrefix(name, "resource.")
	for name != "" {
		if a, err := graph.ParseAddress(name); err == nil {
			if strings.Contains(a.Type, "_") {
				return name
			}
			return ""
		}
		i := strings.LastIndexByte(name, '.')
		if i < 0 {
			break
		}
		name = name[:i]
	}
	return ""
}
