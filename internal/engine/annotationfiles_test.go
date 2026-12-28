package engine_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/ai"
	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/ingest/source"
)

// KW-37 and KW-41: which annotation files count, and what becomes of two.
func TestAnnotationFilesOfTheSource(t *testing.T) {
	t.Parallel()
	in := plans("hybrid_network")
	code, err := os.ReadFile(filepath.Join(in.Source, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		files map[string]string // in the source folder
		// The queues in the graph, and the correction in the report.
		upstream, corrected []string
		id                  string
	}{
		"the option adds to the file": {
			map[string]string{"terravision.yml": "add:\n  aws_sqs_queue.folder: {}\n"},
			[]string{"aws_sqs_queue.option"},
			[]string{"aws_sqs_queue.folder", "aws_sqs_queue.option"},
			"KW-37",
		},
		"another name": {
			map[string]string{"old-terravision.yml": "add:\n  aws_sqs_queue.folder: {}\n"},
			[]string{"aws_sqs_queue.option"},
			[]string{"aws_sqs_queue.option"},
			"KW-41",
		},
		"a module's file": {
			map[string]string{
				"module.tf": "module \"m\" {\n  source = \"./m\"\n}\n", "m/main.tf": "locals {\n  a = 1\n}\n",
				"m/terravision.yml": "add:\n  aws_sqs_queue.module: {}\n",
			},
			[]string{"aws_sqs_queue.module"},
			[]string{"aws_sqs_queue.option"},
			"KW-41",
		},
	} {
		dir := t.TempDir()
		c.files["main.tf"] = string(code)
		for file, text := range c.files {
			path := filepath.Join(dir, file)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, opt := range []engine.Options{compat(), engine.DefaultOptions()} {
			opt.Annotations = writeFile(t, "option.yml", "add:\n  aws_sqs_queue.option: {}\n")
			corrects := opt.Steps.Corrections.Len() > 0
			st, report := compile(t, engine.Input{Source: dir, PlanFile: in.PlanFile, GraphFile: in.GraphFile}, opt)
			var got []string
			for _, node := range []string{"aws_sqs_queue.folder", "aws_sqs_queue.module", "aws_sqs_queue.option"} {
				if st.Graph.Has(node) {
					got = append(got, node)
				}
			}
			want := c.upstream
			if corrects {
				want = c.corrected
			}
			if !slices.Equal(got, want) || slices.Contains(report.Corrections.Changed, c.id) != corrects {
				t.Errorf("%s, corrected %t: %v, want %v; changed %v", name, corrects, got, want, report.Corrections.Changed)
			}
		}
	}
}

// gocasso.yml is found like terravision.yml, joined with it, and wins. The
// comparison with TerraVision does not look for it.
func TestOwnAnnotationFile(t *testing.T) {
	t.Parallel()
	if !slices.Equal(source.AIFileNames(), ai.FileNames()) {
		t.Errorf("files of suggestions: %v for the source, %v for package ai", source.AIFileNames(), ai.FileNames())
	}
	in := plans("hybrid_network")
	code, err := os.ReadFile(filepath.Join(in.Source, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for file, text := range map[string]string{
		"main.tf":         string(code),
		"terravision.yml": "title: Theirs\nadd:\n  aws_sqs_queue.theirs: {}\n",
		"gocasso.yml":     "format: 0.3\ntitle: Ours\nadd:\n  aws_sqs_queue.ours: {}\nstack:\n  units: []\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in.Source = dir
	st, report := compile(t, in, engine.DefaultOptions())
	title, _ := st.Annotations.GetStr("title")
	if !st.Graph.Has("aws_sqs_queue.theirs") || !st.Graph.Has("aws_sqs_queue.ours") || title != "Ours" {
		t.Errorf("title %q, annotations %v", title, st.Annotations.Keys())
	}
	warnings := fmt.Sprint(report.Warnings)
	if want := "where they differ gocasso.yml wins"; !strings.Contains(warnings, want) {
		t.Errorf("no %q in\n%s", want, warnings)
	}
	if strings.Contains(warnings, "stack") {
		t.Errorf("a warning about the stack:\n%s", warnings)
	}
	st, _ = compile(t, in, compat())
	if st.Graph.Has("aws_sqs_queue.ours") || !st.Graph.Has("aws_sqs_queue.theirs") {
		t.Error("as TerraVision, gocasso.yml counts")
	}
}

// KW-39 and KW-153: a file of an unknown version is not used, and joining files
// changes no titles.
func TestVersionAndTextsOfAnnotationFiles(t *testing.T) {
	t.Parallel()
	in := plans("hybrid_network")
	code, err := os.ReadFile(filepath.Join(in.Source, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	const unknown, title = "format: 9\nadd:\n  aws_sqs_queue.nine: {}\n", "tv_aws_fargate.jobs"
	for name, c := range map[string]struct {
		folder, option string
		id             string
	}{
		"the file in the folder": {unknown, "add:\n  aws_sqs_queue.other: {}\n", "KW-39"},
		"the file of the option": {"add:\n  aws_sqs_queue.other: {}\n", unknown, "KW-39"},
		"one file":               {unknown, "", "KW-39"},
		"a title like a node":    {"title: " + title + "\n", "add:\n  aws_sqs_queue.other: {}\n", "KW-153"},
	} {
		dir := t.TempDir()
		for file, text := range map[string]string{"main.tf": string(code), "terravision.yml": c.folder} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, corrected := range []bool{true, false} {
			opt := engine.DefaultOptions()
			if !corrected {
				id, err := enrich.ParseCorrection(c.id)
				if err != nil {
					t.Fatal(err)
				}
				opt.Steps.Corrections = opt.Steps.Corrections.Without(id)
			}
			if c.option != "" {
				opt.Annotations = writeFile(t, "option.yml", c.option)
			}
			st, report := compile(t, engine.Input{Source: dir, PlanFile: in.PlanFile, GraphFile: in.GraphFile}, opt)
			if slices.Contains(report.Corrections.Changed, c.id) != corrected {
				t.Errorf("%s, corrected %t: changed %v", name, corrected, report.Corrections.Changed)
			}
			if c.option != "" && !st.Graph.Has("aws_sqs_queue.other") {
				t.Errorf("%s, corrected %t: the other file is not used", name, corrected)
			}
			if c.id == "KW-153" {
				if got, _ := st.Annotations.GetStr("title"); (got == title) != corrected {
					t.Errorf("%s, corrected %t: title %q", name, corrected, got)
				}
				continue
			}
			if st.Graph.Has("aws_sqs_queue.nine") == corrected {
				t.Errorf("%s, corrected %t: used %t", name, corrected, !corrected)
			}
			if warned := strings.Contains(fmt.Sprint(report.Warnings), "declares unsupported format '9'"); corrected && !warned {
				t.Errorf("%s: no warning in %v", name, report.Warnings)
			}
		}
	}
}
