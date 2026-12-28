package engine_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/validate"
)

// The corrections that are about files and not about the graph of Terraform code:
// KW-42 and KW-48; KW-47 has no switch. For KW-73 see TestExactCache in
// internal/ingest/source/getter.
func TestCorrectionsOfFiles(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		graph string
		// What each profile says: an error, or a warning, or nothing.
		upstream, corrected, warning string
	}{
		"good":        {`{"aws_vpc.a": ["aws_subnet.b"], "aws_subnet.b": []}`, "", "", ""},
		"schema":      {`{"$schema": "https://example.com/s.json", "aws_vpc.a": []}`, "", "", ""},
		"envelope":    {`{"$schema": "x", "version": "1", "graph": {"aws_vpc.a": []}}`, "", "", ""},
		"new version": {`{"version": 2, "graph": {"aws_vpc.a": []}}`, "has version 2", "has version 2", ""},
		"bad address": {`{"aws_vpc.a": ["not an address"]}`, "", "'aws_vpc.a': bad target address 'not an address'", ""},
		"repeated":    {`{"aws_vpc.a": ["aws_subnet.b", "aws_subnet.b"]}`, "", "", "aws_vpc.a lists a target more than once"},
	} {
		file := writeFile(t, "in.tvg.json", c.graph)
		for profile, want := range map[string]string{"terravision": c.upstream, "default": c.corrected} {
			opt := engine.DefaultOptions()
			if profile == "terravision" {
				opt = compat()
			}
			st, report, err := engine.Compile(t.Context(), engine.Input{Source: file}, opt)
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("%s, %s: error %v, want %q", name, profile, err, want)
				continue
			}
			if err != nil {
				continue
			}
			if st.Graph.Keys()[0] != "aws_vpc.a" {
				t.Errorf("%s, %s: %v", name, profile, st.Graph.Keys())
			}
			warned := strings.Join(report.Messages(true), "\n")
			if profile == "default" && (c.warning == "") != (warned == "") || !strings.Contains(warned, c.warning) && profile == "default" {
				t.Errorf("%s: warnings %q, want %q", name, warned, c.warning)
			}
			if got := st.Graph.Get("aws_vpc.a").Len(); name == "repeated" && got != map[string]int{"terravision": 2, "default": 1}[profile] {
				t.Errorf("%s: %d targets", profile, got)
			}
		}
	}
}

// KW-42: a mistyped section is not passed over in silence, whether there is one
// annotation file or two.
func TestUnknownSectionOfAnnotations(t *testing.T) {
	t.Parallel()
	in := plans("hybrid_network")
	for _, both := range []bool{false, true} {
		dir := t.TempDir()
		files := []string{"main.tf"}
		for _, file := range files {
			data, err := os.ReadFile(filepath.Join(in.Source, file)) //nolint:gosec // a file of testdata
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil { //nolint:gosec // a folder of the test
				t.Fatal(err)
			}
		}
		if both {
			if err := os.WriteFile(filepath.Join(dir, "terravision.yml"), []byte("conect:\n  a.b: [c.d]\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, opt := range []engine.Options{compat(), engine.DefaultOptions()} {
			opt.Annotations = writeFile(t, "option.yml", "titel: X\nflows:\n  f:\n    steps: []\n")
			_, report := compile(t, engine.Input{Source: dir, PlanFile: in.PlanFile, GraphFile: in.GraphFile}, opt)
			warned := strings.Join(report.Messages(true), "\n")
			want := []string{"the annotations have titel, which is not a section", "needs a non-empty list of steps"}
			if both {
				want = append(want, "the annotations have conect, which is not a section")
			}
			for _, w := range want {
				if strings.Contains(warned, w) != opt.Steps.Corrections.Has(enrich.KW42) {
					t.Errorf("both %t, corrected %t: warnings %q", both, opt.Steps.Corrections.Has(enrich.KW42), warned)
				}
			}
			if !both && slices.Contains(report.Corrections.Changed, "KW-42") != opt.Steps.Corrections.Has(enrich.KW42) {
				t.Errorf("changed: %v", report.Corrections.Changed)
			}
		}
	}
}

// The validator must not call a type unknown that has an icon.
func TestExtraTypesAreKnown(t *testing.T) {
	t.Parallel()
	for _, kind := range icons.ExtraTypes() {
		v, err := graph.DecodeJSON([]byte(`{"` + kind + `.x": []}`))
		if err != nil {
			t.Fatal(err)
		}
		if r := validate.Graph(v); !r.OK() || len(r.Warnings) > 0 {
			t.Errorf("%s: %s", kind, r.Text())
		}
	}
}

// KW-201: a flow step on a node that does not exist is not passed over in
// silence, and the warning names the one that was probably meant.
func TestStepsWithoutANode(t *testing.T) {
	t.Parallel()
	in := plans("hybrid_network")
	for _, opt := range []engine.Options{compat(), engine.DefaultOptions()} {
		opt.Annotations = writeFile(t, "option.yml", "format: 0.3\nflows:\n  f:\n    steps:\n      - resource: aws_vpc.mian\n        detail: x\n")
		_, report := compile(t, in, opt)
		warned := strings.Join(report.Messages(true), "\n")
		if got := strings.Contains(warned, "aws_vpc.mian is not in the graph. Did you mean aws_vpc."); got != opt.Steps.Corrections.Has(enrich.KW201) {
			t.Errorf("corrected %t: warnings %q", opt.Steps.Corrections.Has(enrich.KW201), warned)
		}
	}
}

// KW-206: the list of services has the names that the graph has.
func TestServicesHaveExportedNames(t *testing.T) {
	t.Parallel()
	const file = "../../testdata/corrections/KW-16/input.json"
	for want, opt := range map[string]engine.Options{"aws_rds_postgres": compat(), "tv_aws_rds_postgres": engine.DefaultOptions()} {
		st, _ := compile(t, engine.Input{Source: file}, opt)
		data, err := engine.ExportGraph(st, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `"`+want+`"`) {
			t.Errorf("%s is not in %s", want, data)
		}
	}
}
