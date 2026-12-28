package getter

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// KW-73: the cache tells versions apart, and fetches again what can change.
func TestExactCache(t *testing.T) {
	clones := 0
	var fail error
	g := &Getter{CacheDir: t.TempDir(), Exact: true}
	var warnings []string
	g.Warn = func(w string) { warnings = append(warnings, w) }
	g.Clone = func(_ context.Context, _, ref, dir string) error {
		if fail != nil {
			return fail
		}
		clones++
		write(t, dir, map[string]string{"main.tf": ref, "sub/main.tf": "sub " + ref})
		return nil
	}
	get := func(source, content string, wantClones int) string {
		t.Helper()
		dir, err := g.Get(t.Context(), Request{Source: source, Call: "vpc"})
		if err != nil {
			t.Fatal(err)
		}
		if got := read(t, dir, "main.tf"); got != content || clones != wantClones {
			t.Errorf("%s: %q after %d clones, want %q after %d", source, got, clones, content, wantClones)
		}
		return dir
	}
	const repo = "git::https://github.com/o/r"
	get(repo+"//sub?ref=v1.0.0", "sub v1.0.0", 1)
	get(repo+"//sub?ref=v2.0.0", "sub v2.0.0", 2)
	get(repo+"?ref=v2.0.0", "v2.0.0", 3)
	tag := get(repo+"//sub?ref=v1.0.0", "sub v1.0.0", 3)
	branch := get(repo+"?ref=main", "main", 4)
	if get(repo+"?ref=main", "main", 4) != branch {
		t.Error("another folder the second time")
	}
	if !strings.HasSuffix(filepath.Base(branch), ";vpc;") {
		t.Errorf("%s: the name of the call has to be in the path", branch)
	}

	old := time.Now().Add(-maxAge - time.Hour)
	for _, dir := range []string{branch, filepath.Dir(tag)} {
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	get(repo+"//sub?ref=v1.0.0", "sub v1.0.0", 4) // a version stays what it is
	fail = errors.New("offline")
	get(repo+"?ref=main", "main", 4)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "offline") {
		t.Errorf("warnings %q", warnings)
	}
	fail = nil
	get(repo+"?ref=main", "main", 5)
	get(repo+"?ref=main", "main", 5)
}

func TestExactNames(t *testing.T) {
	t.Parallel()
	seen := map[string]Request{}
	for _, r := range []Request{
		{Source: "o/vpc/aws"},
		{Source: "o/vpc/aws", Version: "5.0.0"},
		{Source: "o/vpc/aws", Version: "~> 5.0"},
		{Source: "o/vpc/aws", Version: ">= 5.0"},
		{Source: "o/vpc/aws", Version: "<= 5.0"},
		{Source: "git::https://h/r"},
		{Source: "git::https://h/r//a?ref=x"},
		{Source: "git::https://h/r//a?ref=X"},
		{Source: "git::https://h/r//a?ref=x/y"},
	} {
		kind, at := locate(r.Source)
		name := strings.ToLower(exactName(kind, at, r))
		if other, ok := seen[name]; ok {
			t.Errorf("%v and %v are both %s", r, other, name)
		}
		if strings.ContainsAny(name, `/\<>:"|?*;`) {
			t.Errorf("%s cannot be a folder everywhere", name)
		}
		seen[name] = r
	}
	for want, requests := range map[bool][]Request{
		true:  {{Source: "o/vpc/aws", Version: "= 5.0.0"}, {Source: "git::https://h/r?ref=v1.2.3"}, {Source: "git::https://h/r?ref=0123abc"}},
		false: {{Source: "o/vpc/aws"}, {Source: "o/vpc/aws", Version: "~> 5.0.0"}, {Source: "git::https://h/r?ref=main"}, {Source: "https://h/a.zip"}},
	} {
		for _, r := range requests {
			if kind, at := locate(r.Source); fixed(kind, at, r) != want {
				t.Errorf("%v: fixed = %v", r, !want)
			}
		}
	}
}

// KW-185: the parts of an address.
func TestExactAddresses(t *testing.T) {
	t.Parallel()
	g := &Getter{ExactAddresses: true}
	for source, want := range map[string]struct {
		kind              kind
		url, folder, ref  string
		upstreamIsTheSame bool
	}{
		"git::https://h/r?depth=1&ref=v1":             {kindGit, "https://h/r", "", "v1", false},
		"git::https://h/r//a?ref=v1&depth=1":          {kindGit, "https://h/r", "a", "v1", false},
		"git::https://h/r.zip?ref=v1":                 {kindGit, "https://h/r.zip", "", "v1", false},
		"github.com/o/r//a?ref=v1":                    {kindGit, "https://github.com/o/r", "a", "v1", true},
		"git::ssh://git@github.com/o/r.git//a?ref=v1": {kindGit, "ssh://git@github.com/o/r.git", "a", "v1", true},
		"https://h/m.zip//a?X-Sig=a%2Fb&archive=zip":  {kindArchive, "https://h/m.zip?X-Sig=a%2Fb", "a", "", false},
		"https://h/m.zip?archive=zip":                 {kindArchive, "https://h/m.zip", "", "", false},
		"o/vpc/aws//a":                                {kindRegistry, "o/vpc/aws", "a", "", true},
	} {
		kind, at := g.locate(source)
		if at != (location{want.url, want.folder, want.ref}) || kind != want.kind {
			t.Errorf("%s: %v %+v", source, kind, at)
		}
		oldKind, old := locate(source)
		if (oldKind == kind && old == at) != want.upstreamIsTheSame {
			t.Errorf("%s: without the correction %v %+v", source, oldKind, old)
		}
	}
}

// KW-185: an archive is asked for with its signature, which shows nowhere.
func TestSignedArchive(t *testing.T) {
	archive := zipball(t, entry{name: "main.tf", content: "x"})
	asked := ""
	status := http.StatusOK
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		asked = r.URL.String()
		if status == 0 {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: status, Status: "", Body: io.NopCloser(bytes.NewReader(archive)), Request: r}, nil
	})}
	var told []string
	g := &Getter{CacheDir: t.TempDir(), Client: client, Exact: true, ExactAddresses: true, Log: func(s string) { told = append(told, s) }}
	const signed = "https://h.example.com/m.zip?X-Sig=secret"
	dir, err := g.Get(t.Context(), Request{Source: signed, Call: "m"})
	if err != nil || read(t, dir, "main.tf") != "x" || asked != signed {
		t.Errorf("%v, asked for %s", err, asked)
	}
	status = 0
	_, err = g.Get(t.Context(), Request{Source: strings.Replace(signed, "m.zip", "n.zip", 1), Call: "m"})
	if err == nil {
		t.Fatal("no error")
	}
	if all := strings.Join(append(told, dir, err.Error()), "\n"); strings.Contains(all, "secret") {
		t.Errorf("the signature is in %s", all)
	}
}

// KW-186: which release is taken.
func TestReleases(t *testing.T) {
	t.Parallel()
	versions := []string{"5.48.0", "5.9.1", "6.0.0", "7.0.0-beta1", "5.47.2"}
	for constraint, want := range map[string][2]string{ // the reference's, ours
		"":                 {"", "6.0.0"},
		"5.48":             {"", "5.48.0"},
		"= 5.48":           {"", "5.48.0"},
		"~> 5.0":           {"5.48.0", "5.48.0"},
		"~> 5.47.0":        {"5.47.2", "5.47.2"},
		">= 5.0, != 6.0.0": {"", "5.48.0"},
		"< 6":              {"5.48.0", "5.48.0"},
		"<= 6":             {"5.48.0", "6.0.0"},
		"> 9":              {"", "6.0.0"},
	} {
		warned := 0
		g := &Getter{Releases: true, Warn: func(string) { warned++ }}
		if got := resolveVersion(constraint, versions); got != want[0] {
			t.Errorf("%q: the reference takes %q", constraint, got)
		}
		if got := g.release("m", constraint, versions); got != want[1] || (warned > 0) != (constraint == "> 9") {
			t.Errorf("%q: %q, %d warnings, want %q", constraint, got, warned, want[1])
		}
	}
}
