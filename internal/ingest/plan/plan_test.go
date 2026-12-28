package plan_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
)

func TestLoad(t *testing.T) {
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	if _, err := w.Create("tfplan"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		data   string
		reason plan.Reason
		text   string
	}{
		"binary plan":     {archive.String(), plan.Binary, "convert it with: tofu show -json tfplan.bin > plan.json"},
		"not UTF-8":       {"{\xff}", plan.Binary, "binary .tfplan"},
		"text":            {"hello", plan.Binary, "File is not valid JSON"},
		"four spaces":     {"    {}", plan.Binary, "File is not valid JSON"}, // as upstream
		"empty":           {"", plan.Binary, "File is not valid JSON"},
		"broken":          {`{"a": `, plan.NotJSON, "File is not valid JSON: "},
		"no changes key":  {`{"format_version": "1.2"}`, plan.NotAPlan, "Missing 'resource_changes' key"},
		"empty changes":   {`{"resource_changes": []}`, plan.NoResources, "zero resource changes"},
		"changes is text": {`{"resource_changes": "x"}`, plan.NotAPlan, "not a list"},
	} {
		_, err := plan.Load([]byte(c.data), "tofu", nil)
		var e *plan.Error
		if !errors.As(err, &e) || e.Reason != c.reason || !strings.Contains(e.Message, c.text) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var warnings []string
	warn := func(s string) { warnings = append(warnings, s) }
	for _, ok := range []string{
		`{"format_version":"1.2","resource_changes":[{}]}`, "\n {\"format_version\":\"\",\"resource_changes\":[{}]}",
	} {
		if _, err := plan.Load([]byte(ok), "terraform", warn); err != nil || warnings != nil {
			t.Errorf("%s: %v %v", ok, err, warnings)
		}
	}
	if _, err := plan.Load([]byte(`{"format_version":"2.0","resource_changes":[{}]}`), "terraform", warn); err != nil {
		t.Error(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Unrecognized plan format version '2.0'") {
		t.Error(warnings)
	}
}

// What ">" writes in Windows PowerShell 5, and what editors on Windows save.
func TestEncodings(t *testing.T) {
	const text = "{\"format_version\":\"1.2\",\"resource_changes\":[{\"address\":\"aws_vpc.zürich\"}]}\r\n"
	utf16LE := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(text)) {
		utf16LE = binary.LittleEndian.AppendUint16(utf16LE, u)
	}
	want, err := plan.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"byte order mark": []byte("\ufeff" + text), "UTF-16": utf16LE} {
		for _, read := range []func([]byte) (*graph.Dict, error){
			plan.Decode, func(b []byte) (*graph.Dict, error) { return plan.Load(b, "terraform", nil) },
		} {
			if got, err := read(data); err != nil || graph.PyRepr(got) != graph.PyRepr(want) {
				t.Errorf("%s: %v, %v", name, got, err)
			}
		}
	}
}

func TestCheckInputs(t *testing.T) {
	dir := t.TempDir()
	p, g := filepath.Join(dir, "plan.json"), filepath.Join(dir, "graph.dot")
	for _, f := range []string{p, g} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ plan, graph, source, text string }{
		{"", "", ".", ""},
		{p, g, dir, ""},
		{p, g, "https://github.com/o/r", ""},
		{"", g, dir, "--graphfile requires --planfile."},
		{p, "", dir, "--planfile requires --graphfile and --source."},
		{p, g, ".", "--planfile requires --graphfile and --source."},
		{p, g, "x.JSON", "--source must be a directory"},
		{p + "x", g, dir, "Plan file not found: "},
		{p, g + "x", dir, "Graph file not found: "},
	} {
		err := plan.CheckInputs(c.plan, c.graph, c.source)
		if (err == nil) != (c.text == "") || err != nil && !strings.Contains(err.Error(), c.text) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
