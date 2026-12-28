package overlay

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// FindingsID is the ID of the overlay that [ReadFindings] returns.
const FindingsID = "findings"

// finding is one result of a scanner.
type finding struct {
	address string // "" if the result names no resource
	match   Match
	row     Row
}

// ReadFindings reads the results of a security scanner: SARIF 2.1.0 from any
// program, or the JSON of Checkov or Trivy. The content decides which. The name
// is for messages. Passed and suppressed checks are left out.
//
// SARIF names a file and a line rather than a resource; locate finds the
// resource there. It may be nil.
func ReadFindings(name string, data []byte, r *redact.Redactor, locate Locator) (Overlay, error) {
	var kind struct {
		Runs    json.RawMessage `json:"runs"`
		Results json.RawMessage `json:"Results"`
	}
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	tool, list, err := "", []finding(nil), json.Unmarshal(data, &kind)
	// Names of JSON fields match in any case here, so the Results of Trivy, a
	// list, and the results of Checkov, an object, land in one field.
	switch isList := strings.HasPrefix(strings.TrimSpace(string(kind.Results)), "["); {
	case err != nil && strings.HasPrefix(strings.TrimSpace(string(data)), "["):
		tool = "checkov"
		list, err = parseCheckov(data)
	case err != nil:
		err = notThe("SARIF or the JSON of Checkov or Trivy", err)
	case len(kind.Runs) > 0:
		tool, list, err = parseSARIF(data, locate)
	case isList || looksLikeTrivy(data):
		tool = "trivy"
		list, err = parseTrivy(data)
	case len(kind.Results) > 0 || looksLikeEmptyCheckov(data):
		tool = "checkov"
		list, err = parseCheckov(data)
	default:
		err = errors.New("it is neither SARIF nor the JSON of Checkov or Trivy")
	}
	if err != nil {
		return Overlay{}, fmt.Errorf("cannot read the findings in %s: %w", name, err)
	}
	return collect(tool, list, r), nil
}

// looksLikeTrivy recognises a report without results.
func looksLikeTrivy(data []byte) bool {
	var d struct{ SchemaVersion, ArtifactName json.RawMessage }
	return json.Unmarshal(data, &d) == nil && d.SchemaVersion != nil && d.ArtifactName != nil
}

// looksLikeEmptyCheckov recognises what Checkov prints if it had nothing to
// check: only the counts.
func looksLikeEmptyCheckov(data []byte) bool {
	var d struct {
		Passed  *int   `json:"passed"`
		Failed  *int   `json:"failed"`
		Version string `json:"checkov_version"`
	}
	return json.Unmarshal(data, &d) == nil && d.Passed != nil && d.Failed != nil && d.Version != ""
}

func collect(tool string, list []finding, r *redact.Redactor) Overlay {
	type key struct {
		address string
		match   Match
	}
	o := Overlay{ID: FindingsID, Title: "Findings", Source: tool}
	at := map[key]int{}
	for _, f := range list {
		f.row.Text = r.Text(f.row.Text)
		if !strings.HasPrefix(f.row.Link, "https://") {
			f.row.Link = ""
		}
		if f.address == "" {
			o.Loose = append(o.Loose, f.row)
			continue
		}
		k := key{f.address, f.match}
		i, ok := at[k]
		if !ok {
			i = len(o.Facts)
			at[k] = i
			o.Facts = append(o.Facts, Fact{Address: f.address, Match: f.match})
		}
		if !slices.Contains(o.Facts[i].Rows, f.row) {
			o.Facts[i].Rows = append(o.Facts[i].Rows, f.row)
		}
	}
	worst := func(a, b Row) int {
		return cmp.Or(cmp.Compare(b.Severity, a.Severity), cmp.Compare(a.Label, b.Label), cmp.Compare(a.Text, b.Text), cmp.Compare(a.Where, b.Where))
	}
	for i := range o.Facts {
		f := &o.Facts[i]
		slices.SortFunc(f.Rows, worst)
		f.Badge = Badge{Count: len(f.Rows), Severity: f.Rows[0].Severity}
	}
	slices.SortFunc(o.Loose, worst)
	slices.SortStableFunc(o.Facts, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(a.Address, b.Address), cmp.Compare(a.Match, b.Match))
	})
	return o
}

// parseCheckov is parse_checkov. Checkov prints one report, or a list with one
// for each kind of code. It names resources by their full address.
func parseCheckov(data []byte) ([]finding, error) {
	type report struct {
		Results struct {
			Failed []struct {
				ID        string `json:"check_id"`
				Name      string `json:"check_name"`
				Address   string `json:"resource_address"`
				Resource  string `json:"resource"`
				Severity  string `json:"severity"`
				Guideline string `json:"guideline"`
				File      string `json:"file_path"`
				Lines     []int  `json:"file_line_range"`
			} `json:"failed_checks"`
		} `json:"results"`
	}
	var reports []report
	if strings.HasPrefix(strings.TrimSpace(string(data)), "[") {
		if err := json.Unmarshal(data, &reports); err != nil {
			return nil, notThe("the JSON of Checkov", err)
		}
	} else {
		reports = make([]report, 1)
		if err := json.Unmarshal(data, &reports[0]); err != nil {
			return nil, notThe("the JSON of Checkov", err)
		}
	}
	var list []finding
	for _, rep := range reports {
		for _, c := range rep.Results.Failed {
			f := finding{
				address: cmp.Or(c.Address, c.Resource), match: ByResource,
				row: Row{Label: c.ID, Text: c.Name, Severity: ParseSeverity(c.Severity), Link: c.Guideline},
			}
			if len(c.Lines) > 0 {
				f.row.Where = sourcePlace(c.File, c.Lines[0])
			}
			list = append(list, f)
		}
	}
	return list, nil
}

// hashSuffix is what Trivy adds to the name of a resource in a module.
var hashSuffix = regexp.MustCompile(`_[0-9a-f]{32}$`)

// parseTrivy is parse_trivy. Trivy names the resources of a plan without their
// module, so its findings match by type and name.
func parseTrivy(data []byte) ([]finding, error) {
	var report struct {
		Results []struct {
			Target            string
			Misconfigurations []struct {
				ID, AVDID, Title, Severity, Status, PrimaryURL string
				CauseMetadata                                  struct {
					Resource  string
					StartLine int
				}
			}
		}
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, notThe("the JSON of Trivy", err)
	}
	var list []finding
	for _, res := range report.Results {
		for _, m := range res.Misconfigurations {
			if m.Status != "" && m.Status != "FAIL" {
				continue
			}
			f := finding{
				match: ByName,
				row: Row{
					Label: cmp.Or(m.ID, m.AVDID), Text: m.Title, Severity: ParseSeverity(m.Severity), Link: m.PrimaryURL,
					Where: sourcePlace(res.Target, m.CauseMetadata.StartLine),
				},
			}
			f.address = hashSuffix.ReplaceAllString(cmp.Or(addressIn(m.CauseMetadata.Resource), m.CauseMetadata.Resource), "")
			if strings.HasPrefix(f.address, "module.") {
				f.match = ByResource
			}
			list = append(list, f)
		}
	}
	return list, nil
}

// sourcePlace is file:line for a source file. A scanned plan is a temporary
// file whose name means nothing.
func sourcePlace(file string, line int) string {
	if !isSource(file) {
		return ""
	}
	file = strings.TrimPrefix(file, "/")
	if line <= 0 {
		return file
	}
	return fmt.Sprintf("%s:%d", file, line)
}
