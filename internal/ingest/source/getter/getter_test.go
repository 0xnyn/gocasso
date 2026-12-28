package getter

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func offline(t *testing.T) *http.Client {
	return &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("request to %s", r.URL)
		return nil, errors.New("offline")
	})}
}

type recordedCase struct {
	Source, Version, Path string
	Clone, Ref, Download  string
	Exit                  bool
	TokenTo               []string `json:"token_to"`
}

// better lists the sources that end the reference with an error but work here,
// with the URL that is fetched.
func better() map[string]string {
	return map[string]string{
		"tf.corp.io/o/full/aws//sub":                       "https://git.corp.io/o/full.git",
		"tf.corp.io/o/git/aws":                             "https://git.corp.io/o/git.git",
		"git::https://git.corp.internal/o/r.git//a?ref=v1": "https://git.corp.internal/o/r.git",
	}
}

// TestLikeGitlibs compares with the reference, which was given the same answers
// from the web: tools/fixtures/source/getter.py.
func TestLikeGitlibs(t *testing.T) {
	data, err := os.ReadFile("testdata/gitlibs.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Web   map[string][3]json.RawMessage
		Cases []recordedCase
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	for _, c := range recorded.Cases {
		t.Run(c.Source+" "+c.Version, func(t *testing.T) {
			var got recordedCase
			g := &Getter{CacheDir: t.TempDir()}
			g.Getenv = func(name string) string {
				if slices.Contains([]string{"TF_TOKEN_tf_corp_io", "TF_TOKEN_other_corp_io", "TF_TOKEN_plain_corp_io"}, name) {
					return "secret"
				}
				return ""
			}
			g.Clone = func(_ context.Context, url, ref, _ string) error {
				got.Clone, got.Ref = url, ref
				return nil
			}
			g.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "" && !slices.Contains(got.TokenTo, r.URL.Host) {
					got.TokenTo = append(got.TokenTo, r.URL.Host)
				}
				answer, ok := recorded.Web[r.Method+" "+r.URL.String()]
				if !ok {
					if isArchive(r.URL.String()) {
						got.Download = r.URL.String()
						return emptyArchive(got.Download), nil
					}
					return nil, errors.New("connection refused")
				}
				w := httptest.NewRecorder()
				var status int
				var header map[string]string
				if json.Unmarshal(answer[0], &status) != nil || json.Unmarshal(answer[1], &header) != nil {
					t.Fatal("bad recording")
				}
				for k, v := range header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(status)
				if string(answer[2]) != "null" {
					_, _ = w.Write(answer[2])
				}
				return w.Result(), nil
			})}
			dir, err := g.Get(t.Context(), Request{Source: c.Source, Call: "call", Version: c.Version})
			if want := better()[c.Source]; want != "" {
				if !c.Exit || err != nil || got.Clone+got.Download != want {
					t.Errorf("got %+v, %v, want %s where the reference fails", got, err, want)
				}
				return
			}
			if (err != nil) != c.Exit {
				t.Fatalf("error %v, reference exits: %v", err, c.Exit)
			}
			if err == nil {
				got.Path, _ = filepath.Rel(g.CacheDir, dir)
				got.Path = filepath.ToSlash(got.Path)
			}
			got.Source, got.Version, got.Exit = c.Source, c.Version, c.Exit
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(c)
			// How far it got before an error does not matter, except for tokens.
			if string(a) != string(b) && (err == nil || !slices.Equal(got.TokenTo, c.TokenTo)) {
				t.Errorf("\n got %s\nwant %s", a, b)
			}
		})
	}
}

func emptyArchive(url string) *http.Response {
	var b bytes.Buffer
	if strings.HasSuffix(url, ".zip") {
		_ = zip.NewWriter(&b).Close()
	} else {
		_ = tar.NewWriter(&b).Close()
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(&b), Header: http.Header{}}
}

// TestNothingLeavesForNonsense: the reference asks the public registry for all
// of these.
func TestNothingLeavesForNonsense(t *testing.T) {
	for _, req := range []Request{
		{Source: "./gone", Call: "a"},
		{Source: "../../secret-project", Call: "a"},
		{Source: "/home/me/project", Call: "a"},
		{Source: "${var.source}", Call: "a"},
		{Source: "o/r/aws", Call: "../../x"},
		{Source: "o/r/aws", Call: ""},
		{Source: "git::https://github.com/o/r//../../x", Call: "a"},
		{Source: "git::https://github.com/o/r?ref=-x", Call: "a"},
	} {
		g := &Getter{CacheDir: t.TempDir(), Client: offline(t), Clone: func(context.Context, string, string, string) error {
			t.Errorf("%+v: cloned", req)
			return nil
		}}
		if dir, err := g.Get(t.Context(), req); err == nil {
			t.Errorf("%+v: got %s", req, dir)
		}
	}
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, elem ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(elem...)) //nolint:gosec // G304: the test wrote it
	if err != nil {
		t.Error(err)
	}
	return string(data)
}

func gitRepo(t *testing.T) (dir, firstCommit string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir = t.TempDir()
	run := func(args ...string) string {
		//nolint:gosec // G204: the arguments are the test's own
		cmd := exec.CommandContext(t.Context(), "git", append([]string{
			"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false",
		}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	write(t, dir, map[string]string{"main.tf": "one", "sub/main.tf": "sub one"})
	run("add", ".")
	run("commit", "-qm", "one")
	run("tag", "v1")
	write(t, dir, map[string]string{"main.tf": "two", "vpc/main.tf": "inner"})
	run("add", ".")
	run("commit", "-qm", "two")
	return dir, run("rev-parse", "v1")
}

func TestGit(t *testing.T) {
	repo, commit := gitRepo(t)
	for _, c := range []struct{ source, want string }{
		{"git::" + repo, "two"},
		{"git::file://" + repo, "two"},
		{"git::file://" + repo + "?ref=v1", "one"},
		{"git::file://" + repo + "?ref=" + commit, "one"},
		{"git::file://" + repo + "//sub?ref=v1", "sub one"},
	} {
		g := &Getter{CacheDir: filepath.Join(t.TempDir(), "new"), Client: offline(t)}
		dir, err := g.Get(t.Context(), Request{Source: c.source, Call: "vpc"})
		if err != nil {
			t.Errorf("%s: %v", c.source, err)
			continue
		}
		if got := read(t, dir, "main.tf"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.source, got, c.want)
		}
		if parts := strings.Split(dir, ";"); len(parts) != 3 || parts[1] != "vpc" {
			t.Errorf("%s: no ;vpc; in %s", c.source, dir)
		}
	}
}

func TestGitFailureLeavesNothing(t *testing.T) {
	repo, _ := gitRepo(t)
	g := &Getter{CacheDir: t.TempDir()}
	for _, source := range []string{
		"git::file://" + repo + "?ref=gone", "git::file://" + repo + "/gone", "git::ext::touch " + repo + "/x",
	} {
		if dir, err := g.Get(t.Context(), Request{Source: source, Call: "a"}); err == nil {
			t.Errorf("%s: got %s", source, dir)
		}
	}
	if entries, _ := os.ReadDir(g.CacheDir); len(entries) > 0 {
		t.Errorf("left in the cache: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(repo, "x")); err == nil {
		t.Error("ext:: ran a program")
	}
}

func TestCacheIsUsedAsItIs(t *testing.T) {
	repo, _ := gitRepo(t)
	g := &Getter{CacheDir: t.TempDir()}
	get := func(source, call string) string {
		dir, err := g.Get(t.Context(), Request{Source: source, Call: call})
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	source := "git::file://" + repo
	first := get(source, "vpc")
	g.Clone = func(context.Context, string, string, string) error { return errors.New("cloned again") }
	if again := get(source, "vpc"); again != filepath.Join(first, "vpc") {
		t.Errorf("got %s: a cached module is its folder with the name of the call", again)
	}
	if got := get(source+"//sub?ref=v1", "vpc"); got != filepath.Join(first, "sub") {
		t.Errorf("got %s: the ref after a subfolder is not part of the name", got)
	}
	if _, err := g.Get(t.Context(), Request{Source: source, Call: "other"}); err == nil {
		t.Error("another call must have its own copy")
	}
}

func TestAdoptsWhatTerraformHas(t *testing.T) {
	local := t.TempDir()
	write(t, local, map[string]string{
		"main.tf": "root", ".git/config": "x", "modules/a/main.tf": "a", "modules/b/main.tf": "b",
	})
	if err := os.Symlink("gone", filepath.Join(local, "dangling")); err != nil {
		t.Fatal(err)
	}
	g := &Getter{CacheDir: t.TempDir(), Client: offline(t)}
	get := func(source, local string) string {
		dir, err := g.Get(t.Context(), Request{Source: source, Call: "m", Local: local})
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	dir := get("tam/x/aws//modules/a", filepath.Join(local, "modules/a"))
	if want := filepath.Join(g.CacheDir, "tam_x_aws;m;", "modules/a"); dir != want {
		t.Errorf("got %s, want %s", dir, want)
	}
	if read(t, dir, "main.tf") != "a" || read(t, dir, "../b/main.tf") != "b" {
		t.Error("the package is not complete")
	}
	if _, err := os.Stat(filepath.Join(dir, "../../.git")); err == nil {
		t.Error(".git was copied")
	}
	// An upgrade shows, unlike with a module that was downloaded here.
	write(t, local, map[string]string{"modules/a/main.tf": "a2"})
	if dir := get("tam/x/aws//modules/a", filepath.Join(local, "modules/a")); read(t, dir, "main.tf") != "a2" {
		t.Error("the copy is stale")
	}
}

type entry struct {
	name, content, link string
	kind                byte
}

func tarball(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for _, e := range entries {
		if e.kind == 0 {
			e.kind = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Typeflag: e.kind, Linkname: e.link, Size: int64(len(e.content)), Mode: 0o644}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func zipball(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, e := range entries {
		w, err := z.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestArchives(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside")
	many := make([]entry, maxEntries+1)
	for i := range many {
		many[i].name = "x"
	}
	good := []entry{{name: "top/", kind: tar.TypeDir}, {name: "top/main.tf", content: "main"}, {name: "top/sub/main.tf", content: "sub"}}
	xz := tarball(t, good...)
	if z, err := gzip.NewReader(bytes.NewReader(xz)); err == nil {
		cmd := exec.CommandContext(t.Context(), "xz", "--stdout")
		cmd.Stdin = z
		if xz, err = cmd.Output(); err != nil {
			t.Logf("no xz, not tested: %v", err)
			xz = nil
		}
	}
	files := map[string]struct {
		data []byte
		want string // of top/sub/main.tf, or "" for an error
	}{
		"/good.tgz":     {tarball(t, good...), "sub"},
		"/good.zip":     {zipball(t, good[1:]...), "sub"},
		"/good.tar.xz":  {xz, "sub"},
		"/link.tgz":     {tarball(t, append(good[:2:2], entry{name: "top/sub", kind: tar.TypeSymlink, link: "../top"})...), "main"},
		"/up.tgz":       {tarball(t, entry{name: "../outside", content: "x"}), ""},
		"/up.zip":       {zipball(t, entry{name: "a/../../outside", content: "x"}), ""},
		"/absolute.tgz": {tarball(t, entry{name: outside, content: "x"}), ""},
		"/through.tgz":  {tarball(t, entry{name: "l", kind: tar.TypeSymlink, link: filepath.Dir(outside)}, entry{name: "l/outside", content: "x"}), ""},
		"/upward.tgz":   {tarball(t, entry{name: "l", kind: tar.TypeSymlink, link: "../.."}), ""},
		"/device.tgz":   {tarball(t, entry{name: "d", kind: tar.TypeChar}), ""},
		"/many.tgz":     {tarball(t, many...), ""},
		"/many.zip":     {zipball(t, many...), ""},
		"/broken.tgz":   {tarball(t, good...)[:60], ""},
		"/broken.zip":   {[]byte("PK"), ""},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(file.data)
	}))
	defer server.Close()
	for name, file := range files {
		if file.data == nil {
			continue
		}
		g := &Getter{CacheDir: t.TempDir(), Client: server.Client()}
		dir, err := g.Get(t.Context(), Request{Source: server.URL + name + "//top/sub?x=1", Call: "a"})
		if file.want == "" {
			if entries, _ := os.ReadDir(g.CacheDir); err == nil || len(entries) > 0 {
				t.Errorf("%s: error %v, in the cache %v", name, err, entries)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := read(t, dir, "main.tf"); got != file.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("an archive wrote outside")
	}
	g := &Getter{CacheDir: t.TempDir(), Client: server.Client()}
	if _, err := g.Get(t.Context(), Request{Source: server.URL + "/gone.zip", Call: "a"}); err == nil {
		t.Error("no error for a 404")
	}
}

func TestSizeLimit(t *testing.T) {
	x := &extractor{}
	if err := x.add("a", maxBytes); err != nil {
		t.Error(err)
	}
	if err := x.add("b", 1); !errors.Is(err, errTooLarge) {
		t.Errorf("got %v", err)
	}
}

// TestPrivateRegistry runs the protocol against a real server: discovery, the
// token, a redirect to another host and a relative download URL.
func TestPrivateRegistry(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the token went to another host")
		}
		_, _ = w.Write([]byte(`{"versions": ["1.0.0", "1.1.0", "2.0.0"]}`))
	}))
	defer other.Close()
	archive := tarball(t, entry{name: "modules/x/main.tf", content: "x"})
	var asked []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/v1/") && r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("%s without the token", r.URL.Path)
		}
		switch r.URL.Path {
		case "/.well-known/terraform.json":
			_, _ = w.Write([]byte(`{"modules.v1": "/v1/"}`))
		case "/v1/o/m/aws/versions":
			http.Redirect(w, r, other.URL, http.StatusFound)
		case "/v1/o/m/aws/1.1.0/download":
			w.Header().Set("X-Terraform-Get", "/files/m.tgz")
			w.WriteHeader(http.StatusNoContent)
		case "/files/m.tgz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := server.Client()
	base := client.Transport.(*http.Transport)
	base.TLSClientConfig.RootCAs.AddCert(other.Certificate())
	// Names without a known ending do not count as hosts, so give it one.
	const host = "registry.example.com"
	client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == host {
			u := *r.URL
			u.Host = strings.TrimPrefix(server.URL, "https://")
			c := r.Clone(r.Context())
			c.URL = &u
			resp, err := base.RoundTrip(c)
			if resp != nil {
				resp.Request = r
			}
			return resp, err
		}
		return base.RoundTrip(r)
	})
	g := &Getter{CacheDir: t.TempDir(), Client: client, Getenv: func(name string) string {
		return map[string]string{"TF_TOKEN_registry_example_com": "secret"}[name]
	}}
	dir, err := g.Get(t.Context(), Request{Source: host + "/o/m/aws//modules/x", Call: "m", Version: "~> 1.0"})
	if err != nil {
		t.Fatalf("%v; asked for %v", err, asked)
	}
	if read(t, dir, "main.tf") != "x" {
		t.Error("wrong content")
	}
}
