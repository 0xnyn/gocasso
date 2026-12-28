package mdx

import "testing"

func TestProse(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"plain text":                       "plain text",
		"with --planfile and --graphfile.": "with `--planfile` and `--graphfile`.",
		"(--format=svg), then":             "(`--format=svg`), then",
		"`--already` x-- -- a---b":         "`--already` x-- -- a---b",
		"{a} <b> a<br>b":                   `\{a\} \<b> a<br />b`,
		"~ updated ~~struck~~":             `\~ updated ~~struck~~`,
		`\{kept} ` + "`{code} <x>`":        `\{kept\} ` + "`{code} <x>`",
		"[a --b](./c--d.md#e)":             "[a `--b`](./c--d.md#e)",
		"an ` open {":                      "an ` open \\{",
	} {
		if got := Prose(in); got != want {
			t.Errorf("Prose(%q) = %q, want %q", in, got, want)
		}
		if got := Prose(want); got != want {
			t.Errorf("Prose is not idempotent: %q became %q", want, got)
		}
	}
}

func TestFrontmatterAndComment(t *testing.T) {
	t.Parallel()
	got := Frontmatter(`a "b" <c>`, `a "b" <c>`, "d & e")
	if want := "---\ntitle: \"a \\\"b\\\" <c>\"\ndescription: \"d & e\"\n---\n\n"; got != want {
		t.Errorf("got %q", got)
	}
	if got, want := Comment(`skip: (x) \ y`), `[//]: # (skip: \(x\) \\ y)`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
