package engine_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/graph"
)

// powerShell returns a text as ">" writes it in Windows PowerShell 5: UTF-16,
// little-endian, with a byte order mark.
func powerShell(text string) string {
	out := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(text)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return string(out)
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a file of the tests
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// crlf gives a text the ends of lines of Windows.
func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

// Code, variables and annotations that Git checked out with the ends of lines of
// Windows give the same graph and the same texts.
func TestLinesOfWindows(t *testing.T) {
	t.Parallel()
	const code = `variable "name" {
  type = string
}

/* a comment
   of two lines */
resource "aws_lambda_function" "f" {
  function_name = var.name # who
  description   = <<-EOT
    first
    second
  EOT
  environment {
    variables = {
      QUEUE = aws_sqs_queue.q.arn
    }
  }
}

resource "aws_sqs_queue" "q" {
  name = "${var.name}-q"
}
`
	const notes = `format: "0.1"
title: Orders
connect:
  aws_sqs_queue.q:
    - aws_lambda_function.f: |
        reads
        twice
`
	results := map[string]string{}
	for name, encode := range map[string]func(string) string{"LF": func(s string) string { return s }, "CRLF": crlf} {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		for file, text := range map[string]string{"main.tf": code, "terraform.tfvars": "name = \"orders\"\n", "terravision.yml": notes} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(encode(text)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		in := changes()
		in.Source = dir
		in.PlanFile = writeFile(t, "plan.json", encode(read(t, in.PlanFile)))
		in.GraphFile = writeFile(t, "graph.dot", encode(read(t, in.GraphFile)))
		st, _ := compile(t, in, engine.DefaultOptions())
		data := st.Dict()
		text := graph.PyRepr(data)
		if strings.Contains(text, `\r`) {
			t.Errorf("%s: a carriage return is left: ...%s", name, text[max(0, strings.Index(text, `\r`)-80):][:120])
		}
		results[name] = strings.NewReplacer(filepath.ToSlash(dir), "DIR", strings.ReplaceAll(dir, `\`, `\\`), "DIR").Replace(text)
	}
	if results["LF"] != results["CRLF"] {
		t.Error("the ends of lines change the result")
	}
	if !strings.Contains(results["LF"], "Orders") {
		t.Error("the annotations were not read")
	}
}

// Files that went through PowerShell give what the plain ones do.
func TestFilesFromPowerShell(t *testing.T) {
	t.Parallel()
	encodings := map[string]func(string) string{
		"UTF-16LE":        powerShell,
		"UTF-8 with mark": func(s string) string { return "\ufeff" + s },
		"CRLF":            crlf,
	}
	plain := changes()
	const small = `{"aws_lambda_function.f": ["aws_sqs_queue.q"]}`
	replayed := read(t, dump(t, ""))
	same := func(what string, got, want engine.Input) {
		a, _ := compile(t, got, engine.DefaultOptions())
		b, _ := compile(t, want, engine.DefaultOptions())
		if x, y := graph.PyRepr(a.Graph.ToValue()), graph.PyRepr(b.Graph.ToValue()); x != y || a.Graph.Len() == 0 {
			t.Errorf("%s: %s, want %s", what, x, y)
		}
	}
	for name, encode := range encodings {
		same(name+" graph file", engine.Input{Source: writeFile(t, "g.tvg.json", encode(small))},
			engine.Input{Source: writeFile(t, "g.tvg.json", small)})
		same(name+" tfdata.json", engine.Input{Source: writeFile(t, "tfdata.json", encode(replayed))},
			engine.Input{Source: writeFile(t, "tfdata.json", replayed)})

		in := plain
		in.PlanFile = writeFile(t, "plan.json", encode(read(t, plain.PlanFile)))
		same(name+" plan", in, plain)
		in = plain
		in.GraphFile = writeFile(t, "graph.dot", encode(read(t, plain.GraphFile)))
		same(name+" graph.dot", in, plain)
	}
}

// The files of overlays come from the same shell.
func TestOverlaysFromPowerShell(t *testing.T) {
	t.Parallel()
	folder := filepath.Join("..", "..", "testdata", "overlay")
	st, _ := compile(t, changes(), engine.DefaultOptions())
	costs := `{"version": "0.2", "currency": "USD", "projects": []}`
	for name, opt := range map[string]engine.PageOptions{
		"state":    {StateFile: writeFile(t, "state.json", powerShell(`{"version": 4, "terraform_version": "1.9.0", "resources": []}`))},
		"costs":    {CostFile: writeFile(t, "costs.json", powerShell(costs))},
		"findings": {FindingsFiles: []string{writeFile(t, "f.json", powerShell(read(t, filepath.Join(folder, "scan-checkov-wordpress.json"))))}},
	} {
		if _, _, err := engine.NewPage(t.Context(), st, opt); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
