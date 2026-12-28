package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../.."

func TestSiteIsCurrent(t *testing.T) {
	t.Parallel()
	files, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is out of date; run go generate ./tools/examplesgen", name)
		}
	}
	pages, err := filepath.Glob(filepath.Join(root, pageDir, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		if _, ok := files[pageDir+"/"+filepath.Base(p)]; !ok {
			t.Errorf("%s belongs to no example; run go generate ./tools/examplesgen", p)
		}
	}
	// The groups of docs.json are written by hand.
	nav, err := os.ReadFile(filepath.Join(root, "docs", "docs.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name := range files {
		if page, ok := strings.CutPrefix(name, "docs/"); ok && strings.HasSuffix(page, ".md") {
			if want := `"` + strings.TrimSuffix(page, ".md") + `"`; !strings.Contains(string(nav), want) {
				t.Errorf("docs/docs.json does not list %s", want)
			}
		}
	}
}

func TestConvert(t *testing.T) {
	t.Parallel()
	s := &site{root: root, examples: []example{{Dir: "05-plan-file-ci"}}, files: map[string][]byte{}}
	in := "# Title\n\nWith --flag, see [five](../05-plan-file-ci) and [the guide](../../docs/guide/a.md#b).\n" +
		"<!-- needs: dot -->\n<!-- exit: 3 -->\n```sh\necho {a} <b> --c [d](e)\n```\n"
	want := "With `--flag`, see [five](./05-plan-file-ci.md) and [the guide](../guide/a.md#b).\n\n" +
		"[//]: # (needs: dot)\n[//]: # (exit: 3)\n```sh\necho {a} <b> --c [d](e)\n```\n"
	got, err := s.convert("05-plan-file-ci", in)
	if err != nil || got != want {
		t.Errorf("err %v, got\n%q\nwant\n%q", err, got, want)
	}
	if _, err := s.convert("05-plan-file-ci", "# T\n\n[gone](nowhere.txt)\n"); err == nil {
		t.Error("a link to nothing is no error")
	}
	if _, err := s.convert("05-plan-file-ci", "no heading\n"); err == nil {
		t.Error("no error without a heading")
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	good := example{Title: "t", Summary: "s", Picture: "p", Topics: []string{"ci"}, Next: []string{"n"}, Cloud: "aws", Level: "beginner"}
	if err := check(good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*example){
		"cloud": func(e *example) { e.Cloud = "ibm" },
		"level": func(e *example) { e.Level = "expert" },
		"topic": func(e *example) { e.Topics = []string{"x"} },
		"need":  func(e *example) { e.Needs = []string{"make"} },
		"title": func(e *example) { e.Title = "" },
	} {
		e := good
		change(&e)
		if check(e) == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
