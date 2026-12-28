package getter

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// KW-211: which kind of address a source is, by Terraform's grammar.
func TestClassify(t *testing.T) {
	t.Parallel()
	for source, want := range map[string]struct {
		kind             kind
		url, folder, ref string
	}{
		"https://git.example.invalid/x/y":              {kindGit, "https://git.example.invalid/x/y", "", ""},
		"http://git.example.invalid/x/y.git":           {kindGit, "http://git.example.invalid/x/y.git", "", ""},
		"https://git.company.dev/x/y//infra?ref=v1":    {kindGit, "https://git.company.dev/x/y", "infra", "v1"},
		"https://10.0.0.5:8443/x/y.git?depth=1&ref=b":  {kindGit, "https://10.0.0.5:8443/x/y.git", "", "b"},
		"http://localhost:3000/x/y":                    {kindGit, "http://localhost:3000/x/y", "", ""},
		"ssh://git@git.corp.internal:2222/x/y.git//a":  {kindGit, "ssh://git@git.corp.internal:2222/x/y.git", "a", ""},
		"git://git.corp.internal/x/y.git//a?ref=v2":    {kindGit, "git://git.corp.internal/x/y.git", "a", "v2"},
		"file:///srv/git/x.git//a/b?ref=main":          {kindGit, "file:///srv/git/x.git", "a/b", "main"},
		"git::https://git.company.dev/x/y//a?ref=v1":   {kindGit, "https://git.company.dev/x/y", "a", "v1"},
		"git::ssh://git@git.company.de/x/y.git?ref=v1": {kindGit, "ssh://git@git.company.de/x/y.git", "", "v1"},
		"git::file:///srv/git/x.git":                   {kindGit, "file:///srv/git/x.git", "", ""},
		"git::git@git.company.dev:x/y.git//a?ref=v1":   {kindGit, "git@git.company.dev:x/y.git", "a", "v1"},
		"git@git.company.dev:x/y.git//a?ref=v1":        {kindGit, "git@git.company.dev:x/y.git", "a", "v1"},
		"deploy@git.company.dev:x/y.git":               {kindGit, "deploy@git.company.dev:x/y.git", "", ""},
		"github.com/o/r//a?ref=v1":                     {kindGit, "https://github.com/o/r", "a", "v1"},
		"https://github.com/o/r/a/b":                   {kindGit, "https://github.com/o/r", "a/b", ""},
		"https://files.company.dev/m.zip//a?X-Sig=s":   {kindArchive, "https://files.company.dev/m.zip?X-Sig=s", "a", ""},
		"terraform-aws-modules/vpc/aws":                {kindRegistry, "terraform-aws-modules/vpc/aws", "", ""},
		"terraform-aws-modules/iam/aws//modules/x":     {kindRegistry, "terraform-aws-modules/iam/aws", "modules/x", ""},
		"registry.corp.internal/team/vpc/aws":          {kindRegistry, "registry.corp.internal/team/vpc/aws", "", ""},
		"localhost:8080/team/vpc/aws":                  {kindRegistry, "localhost:8080/team/vpc/aws", "", ""},
	} {
		kind, at, err := (&Getter{}).classify(source)
		if err != nil || kind != want.kind || at != (location{want.url, want.folder, want.ref}) {
			t.Errorf("%s: %v %+v, %v", source, kind, at, err)
		}
		if ok, err := IsAddress(source); err != nil || ok != (want.kind != kindRegistry || strings.Count(want.url, "/") == 3) {
			t.Errorf("%s as --source: %v, %v", source, ok, err)
		}
	}
	for source, reason := range map[string]string{
		"ftp://h/x":                    "not a protocol of Git",
		"hg::https://h/x":              "hg:: is not supported",
		"git::":                        "no address after",
		"https:///x/y":                 "no host",
		"git.company.dev/team/repo":    "without a protocol",
		"github.com/o":                 "repository is missing",
		"infra/prod":                   "no folder that exists",
		"a/b/c/d":                      "no folder that exists",
		"Some Folder/x/y":              "no folder that exists",
		"team/vpc/AWS":                 "no folder that exists",
		"ftp://u:secret@h/x?token=abc": "not a protocol",
	} {
		_, _, err := (&Getter{}).classify(source)
		var wrong *AddressError
		if !errors.As(err, &wrong) || !strings.Contains(err.Error(), reason) || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "abc") {
			t.Errorf("%s: %v, want %q", source, err, reason)
		}
	}
	for _, folder := range []string{"infra/prod/eu", "infra", "./x", "../x", "a.b/c", "/srv/x"} {
		if ok, _ := IsAddress(folder); ok {
			t.Errorf("%s is taken for an address", folder)
		}
	}
}

// KW-211: nothing but an address of the public registry is asked for there. The
// reproduction of defects 20 and 101 of the acceptance tests.
func TestNothingLeaksToTheRegistry(t *testing.T) {
	t.Parallel()
	for _, source := range []string{
		"https://git.example.invalid/x/y", "http://git.example.invalid/x/y", "ssh://git.example.invalid/x/y",
		"file:///nowhere/x/y", "https://git.example.invalid/x/y.git", "git@git.example.invalid:x/y.git",
		"ftp://git.example.invalid/x/y", "git.example.invalid/x/y", "secret-project/infra", "C:/work/infra",
	} {
		for _, exact := range []bool{true, false} {
			asked, cloned := "", ""
			g := &Getter{
				CacheDir: t.TempDir(), Exact: true, ExactAddresses: true, ByGrammar: exact,
				Client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
					asked = r.URL.String()
					return nil, errors.New("offline")
				})},
				Clone: func(_ context.Context, url, _, _ string) error { cloned = url; return nil },
			}
			_, err := g.Get(t.Context(), Request{Source: source, Call: "main"})
			if exact && asked != "" {
				t.Errorf("%s: asked for %s", source, asked)
			}
			if exact && (cloned == "") == (err == nil) {
				t.Errorf("%s: cloned %q, error %v", source, cloned, err)
			}
			if !exact && strings.HasPrefix(source, "https://") && !strings.HasPrefix(asked, publicRegistry) {
				t.Errorf("%s: the reference asks for it, we asked %q", source, asked)
			}
		}
	}
}

// Two repositories never share a folder of the cache.
func TestRepositoryNames(t *testing.T) {
	t.Parallel()
	g := &Getter{CacheDir: t.TempDir(), Exact: true, ExactAddresses: true, ByGrammar: true}
	g.Clone = func(_ context.Context, url, ref, dir string) error {
		write(t, dir, map[string]string{"main.tf": url + " " + ref})
		return nil
	}
	long := "file:///" + strings.Repeat("folder/", 40)
	for _, source := range []string{
		"ssh://git@h.dev/a/b", "ssh://git@h.dev/a/c", "ssh://git@h.dev/a/c?ref=v1", "git://h.dev/a/b", "file:///a/b", "file:///a/c", long + "a", long + "b",
	} {
		dir, err := g.Get(t.Context(), Request{Source: source, Call: "main"})
		if err != nil {
			t.Fatal(err)
		}
		address, ref, _ := strings.Cut(source, "?ref=")
		if got := read(t, dir, "main.tf"); got != address+" "+ref {
			t.Errorf("%s: %s", source, got)
		}
	}
}

// repository makes a bare repository with a module in it and returns its folder.
func repository(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // G204: a test's own arguments
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_TERMINAL_PROMPT=0",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	work, bare := filepath.Join(root, "work"), filepath.Join(root, "infra.git")
	run("init", "--quiet", "--initial-branch=main", work)
	write(t, work, map[string]string{"main.tf": "# root\n", "mod/main.tf": "# one\n"})
	run("-C", work, "add", ".")
	run("-C", work, "commit", "--quiet", "-m", "one")
	run("-C", work, "tag", "v1.0.0")
	write(t, work, map[string]string{"mod/main.tf": "# two\n"})
	run("-C", work, "commit", "--quiet", "-am", "two")
	run("clone", "--quiet", "--bare", work, bare)
	run("-C", bare, "update-server-info") // for plain HTTP
	return bare
}

// Repositories with git itself: from a folder, and from a host whose name has
// none of the endings that the reference knows.
func TestCloneFromAnywhere(t *testing.T) {
	bare := repository(t)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1") // Git for Windows changes line ends
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_SSH_COMMAND", "false")
	server := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(bare))))
	defer server.Close()
	g := &Getter{CacheDir: t.TempDir(), Exact: true, ExactAddresses: true, ByGrammar: true, Client: &http.Client{Transport: transport(
		func(r *http.Request) (*http.Response, error) {
			t.Errorf("asked for %s", r.URL)
			return nil, errors.New("offline")
		})}}
	local := func(rest string) string { return LocalRepository(filepath.Dir(bare), "infra.git"+rest) }
	for source, want := range map[string]string{
		"file://" + filepath.ToSlash(bare):                           "# root\n",
		"file://" + filepath.ToSlash(bare) + "//mod":                 "# two\n",
		"git::file://" + filepath.ToSlash(bare) + "//mod?ref=v1.0.0": "# one\n",
		local(""):                 "# root\n",
		local("//mod?ref=v1.0.0"): "# one\n",
		server.URL + "/infra.git//mod?ref=v1.0.0":                               "# one\n",
		strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + "/infra.git": "# root\n",
	} {
		dir, err := g.Get(t.Context(), Request{Source: source, Call: "main"})
		if err != nil {
			t.Errorf("%s: %v", source, err)
		} else if got := read(t, dir, "main.tf"); got != want {
			t.Errorf("%s: %q, want %q", source, got, want)
		}
	}
	// SSH is what runs for an SSH address, and here that is a program that fails.
	_, err := g.Get(t.Context(), Request{Source: "git@git.example.invalid:x/y.git", Call: "main"})
	if err == nil || !strings.HasPrefix(err.Error(), "git clone") {
		t.Errorf("over SSH: %v", err)
	}
	if got := LocalRepository("", filepath.Join(filepath.Dir(bare), "work")); got != "" {
		t.Errorf("a folder with files is cloned: %s", got)
	}
}
