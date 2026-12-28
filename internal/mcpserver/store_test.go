package mcpserver

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func openStore(t *testing.T, dir, index string) *store {
	t.Helper()
	s, err := newStore(dir, index, slog.New(slog.DiscardHandler))
	must(t, err)
	t.Cleanup(func() { _ = s.close() })
	return s
}

func tempStore(t *testing.T) *store {
	t.Helper()
	return openStore(t, t.TempDir(), t.TempDir())
}

// put writes a set of files and returns its base name.
func put(t *testing.T, s *store, name string, replace bool, files map[string]string) string {
	t.Helper()
	content := map[string][]byte{}
	var endings []string
	for ending, text := range files {
		content[ending] = []byte(text)
		endings = append(endings, ending)
	}
	c, err := s.claim(name, endings, replace, "")
	must(t, err)
	defer c.release()
	must(t, c.write(content))
	return c.base
}

func TestBaseName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		// test_validate_outfile_accepts_plain_names
		"architecture": "architecture", "my-diagram": "my-diagram", "diagram_v2": "diagram_v2", "a.b": "a.b",
		// test_validate_outfile_keeps_only_the_name
		"/home/me/project/three_tier": "three_tier", `C:\Users\me\diagram`: "diagram", "sub/name": "name", `sub\name`: "name",
		"../evil": "evil", "../../etc/passwd": "passwd", "architecture.png": "architecture", "orders.tvg.json": "orders",
		"orders.drawio": "orders", "  architecture  ": "architecture",
		// Ours.
		"Übersicht": "Übersicht", "a:b?c": "a_b_c", "nul": "_nul", "con.x": "_con.x", "x\x00y": "x_y", "trailing. ": "trailing",
		strings.Repeat("é", 80): strings.Repeat("é", 50),
	} {
		if got, err := baseName(in); err != nil || got != want {
			t.Errorf("baseName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// test_validate_outfile_rejects_names_left_empty_or_hidden
	for _, in := range []string{"", "   ", "..", "/", "sub/", ".png", ".hidden"} {
		if got, err := baseName(in); err == nil {
			t.Errorf("baseName(%q) = %q, want an error", in, got)
		}
	}
}

func TestOutputFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openStore(t, filepath.Join(dir, "out", "nested"), "")
	if info, err := os.Stat(s.dir); err != nil || !info.IsDir() {
		t.Errorf("the folder was not made: %v", err)
	}
	file := filepath.Join(dir, "file.txt")
	must(t, os.WriteFile(file, []byte("x"), 0o600))
	if _, err := newStore(file, "", slog.New(slog.DiscardHandler)); err == nil {
		t.Error("a file was accepted as the output folder")
	}
}

// The product decision: the same name replaces our own diagram and nothing else.
func TestReplaceOnlyOurOwnUnchangedFiles(t *testing.T) {
	t.Parallel()
	s := tempStore(t)
	set := func(text string) map[string]string {
		return map[string]string{".png": text, graphEnding: text + " graph"}
	}

	if got := put(t, s, "web", true, set("one")); got != "web" {
		t.Errorf("first: %s", got)
	}
	if got := put(t, s, "web", true, set("two")); got != "web" {
		t.Errorf("an unchanged diagram was not replaced: %s", got)
	}
	if got := put(t, s, "web", false, set("three")); got != "web-2" {
		t.Errorf("without a name nothing may be replaced: %s", got)
	}
	// The user edits one file of the set.
	must(t, os.WriteFile(s.path("web"+graphEnding), []byte("mine"), 0o600))
	if got := put(t, s, "web", true, set("four")); got != "web-2" {
		t.Errorf("after an edit: %s, want web-2, which is ours and unchanged", got)
	}
	for file, want := range map[string]string{"web.png": "two", "web" + graphEnding: "mine", "web-2.png": "four"} {
		if data, err := os.ReadFile(s.path(file)); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", file, data, err, want)
		}
	}
	// A file that was there before.
	must(t, os.WriteFile(s.path("plan.svg"), []byte("theirs"), 0o600))
	if got := put(t, s, "plan", true, map[string]string{".svg": "x"}); got != "plan-2" {
		t.Errorf("a foreign file: %s, want plan-2", got)
	}
	if left, _ := filepath.Glob(s.path(".gocasso-*")); len(left) > 0 {
		t.Errorf("temporary files are left: %v", left)
	}
}

func TestSourceInTheOutputFolderStays(t *testing.T) {
	t.Parallel()
	s := tempStore(t)
	put(t, s, "web", true, map[string]string{".png": "old", graphEnding: "old"})
	source := s.path("web" + graphEnding)
	must(t, os.WriteFile(source, []byte("edited"), 0o600))
	c, err := s.claim("web", []string{".png", graphEnding}, true, source)
	must(t, err)
	defer c.release()
	if c.base != "web" || c.keep != "web"+graphEnding {
		t.Fatalf("claim = %q, keep %q", c.base, c.keep)
	}
	must(t, c.write(map[string][]byte{".png": []byte("new")}))
	if data, err := s.read(source); err != nil || string(data) != "edited" {
		t.Errorf("the source = %q, %v", data, err)
	}
}

func TestFileThatAppearsWhileDrawing(t *testing.T) {
	t.Parallel()
	s := tempStore(t)
	c, err := s.claim("web", []string{".png"}, true, "")
	must(t, err)
	defer c.release()
	must(t, os.WriteFile(s.path("web.png"), []byte("theirs"), 0o600))
	if err := c.write(map[string][]byte{".png": []byte("ours")}); err == nil {
		t.Error("no error")
	}
	if data, _ := os.ReadFile(s.path("web.png")); string(data) != "theirs" {
		t.Errorf("the file was overwritten with %q", data)
	}
	if _, err := s.read(s.path("web.png")); !errors.Is(err, errNotOurs) {
		t.Errorf("read = %v", err)
	}
}

// KW-66: only files this server wrote.
func TestRefusedPaths(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.json")
	must(t, os.WriteFile(secret, []byte("secret"), 0o600))
	s := openStore(t, filepath.Join(outside, "out"), t.TempDir())
	put(t, s, "web", true, map[string]string{".svg": "<svg/>"})
	must(t, os.WriteFile(s.path("service-account.json"), []byte("secret"), 0o600))
	must(t, os.WriteFile(s.path("terraform.tfstate"), []byte("secret"), 0o600))
	must(t, os.MkdirAll(s.dir+"-sibling", 0o700))
	must(t, os.WriteFile(filepath.Join(s.dir+"-sibling", "web.svg"), []byte("secret"), 0o600))
	other := openStore(t, t.TempDir(), "")
	put(t, other, "web", true, map[string]string{".svg": "another server"})

	paths := map[string]string{
		"empty": "", "traversal": s.dir + "/../secret.json", "relative traversal": "../secret.json",
		"relative sibling": "../out-sibling/web.svg", "through a file": s.path("web.svg") + "/../web.svg", "missing folder": "no/../web.svg",
		"relative foreign file": "terraform.tfstate", "dots": "..", "outside": secret, "foreign JSON in the folder": s.path("service-account.json"),
		"foreign file": s.path("terraform.tfstate"), "sibling with the same prefix": filepath.Join(s.dir+"-sibling", "web.svg"),
		"another server's": other.path("web.svg"), "folder": s.dir, "NUL": s.path("web.svg\x00"), "URL": "file://" + s.path("web.svg"),
		"missing": s.path("missing.svg"), "lock": filepath.Join(s.index, "web.json"),
	}
	if runtime.GOOS == "windows" {
		// Windows takes out .. before it looks at any folder, so these are our own file.
		delete(paths, "through a file")
		delete(paths, "missing folder")
	}
	for name, path := range paths {
		if _, err := s.read(path); !errors.Is(err, errNotOurs) {
			t.Errorf("%s: read(%q) = %v", name, path, err)
		}
		if err := s.checkOpen(path); !errors.Is(err, errNotOurs) {
			t.Errorf("%s: checkOpen(%q) = %v", name, path, err)
		}
	}
	for _, path := range []string{s.path("web.svg"), "web.svg", "./web.svg", "../out/web.svg", s.dir + "/./web.svg", s.dir + "/../out/web.svg"} {
		if data, err := s.read(path); err != nil || string(data) != "<svg/>" {
			t.Errorf("our own file as %s: %q, %v", path, data, err)
		}
		if err := s.checkOpen(path); err != nil {
			t.Errorf("our own file as %s: checkOpen = %v", path, err)
		}
	}
}

func TestReplacedFiles(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("making links needs a privilege on Windows")
	}
	secret := filepath.Join(t.TempDir(), "secret")
	must(t, os.WriteFile(secret, []byte("secret"), 0o600))
	s := tempStore(t)
	for name, swap := range map[string]func(path string) error{
		"symlink out":    func(p string) error { return os.Symlink(secret, p) },
		"symlink inside": func(p string) error { return os.Symlink(s.path("target.svg"), p) },
		"hard link":      func(p string) error { return os.Link(secret, p) },
		"folder":         func(p string) error { return os.Mkdir(p, 0o700) },
	} {
		put(t, s, "target", true, map[string]string{".svg": "target"})
		base := put(t, s, strings.ReplaceAll(name, " ", "-"), true, map[string]string{".svg": "ours"})
		path := s.path(base + ".svg")
		must(t, os.Remove(path))
		must(t, swap(path))
		if data, err := s.read(path); err == nil {
			t.Errorf("%s: read returned %q", name, data)
		}
		if err := s.checkOpen(path); !errors.Is(err, errNotOurs) {
			t.Errorf("%s: checkOpen = %v", name, err)
		}
		// Nor is it written through.
		if got := put(t, s, base, true, map[string]string{".svg": "new"}); got == base {
			t.Errorf("%s: written over", name)
		}
	}
	if data, _ := os.ReadFile(secret); string(data) != "secret" { //nolint:gosec // a test
		t.Errorf("the target of a link was changed: %q", data)
	}
	// An edit by the user is fine to open, but diagram_file returns only what
	// gocasso wrote.
	put(t, s, "edited", true, map[string]string{".drawio": "ours"})
	must(t, os.WriteFile(s.path("edited.drawio"), []byte("edited"), 0o600))
	if err := s.checkOpen(s.path("edited.drawio")); err != nil {
		t.Errorf("checkOpen of an edited file = %v", err)
	}
	if _, err := s.read(s.path("edited.drawio")); err == nil || !strings.Contains(err.Error(), "has changed") {
		t.Errorf("read of an edited file = %v", err)
	}
}

// test_buttons_keep_working_after_the_server_restarts
func TestRecordSurvivesARestart(t *testing.T) {
	t.Parallel()
	dir, index := t.TempDir(), t.TempDir()
	first := openStore(t, dir, index)
	put(t, first, "web", true, map[string]string{".svg": "one"})
	second := openStore(t, dir, index)
	if data, err := second.read(second.path("web.svg")); err != nil || string(data) != "one" {
		t.Errorf("read = %q, %v", data, err)
	}
	if got := put(t, second, "web", true, map[string]string{".svg": "two"}); got != "web" {
		t.Errorf("not replaced after a restart: %s", got)
	}
	// Both are running: the first sees what the second wrote.
	if data, err := first.read(first.path("web.svg")); err != nil || string(data) != "two" {
		t.Errorf("read = %q, %v", data, err)
	}
	// Another folder has a record of its own.
	other := openStore(t, t.TempDir(), index)
	must(t, os.WriteFile(other.path("web.svg"), []byte("two"), 0o600))
	if _, err := other.read(other.path("web.svg")); !errors.Is(err, errNotOurs) {
		t.Errorf("read in another folder = %v", err)
	}
	// A list that comes with a project counts for nothing.
	must(t, os.WriteFile(other.path("web.json"), []byte(`{"web.svg":"`+hash([]byte("two"))+`"}`), 0o600))
	if _, err := other.read(other.path("web.svg")); !errors.Is(err, errNotOurs) {
		t.Errorf("read with a planted list = %v", err)
	}
	// Without an index the record ends with the server.
	memory := openStore(t, t.TempDir(), "")
	put(t, memory, "web", true, map[string]string{".svg": "one"})
	if _, err := memory.read(memory.path("web.svg")); err != nil {
		t.Error(err)
	}
	if _, err := openStore(t, memory.dir, "").read(memory.path("web.svg")); !errors.Is(err, errNotOurs) {
		t.Errorf("read without an index after a restart = %v", err)
	}
}

// KW-64, for the files themselves: one server or two with the same folder.
func TestConcurrentClaims(t *testing.T) {
	t.Parallel()
	dir, index := t.TempDir(), t.TempDir()
	stores := []*store{openStore(t, dir, index), openStore(t, dir, index)}
	var mu sync.Mutex
	seen := map[string]string{}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			s, text := stores[i%2], strings.Repeat("x", i+1)
			c, err := s.claim("architecture", []string{".png", ".svg"}, false, "")
			if err != nil {
				t.Error(err)
				return
			}
			defer c.release()
			if err := c.write(map[string][]byte{".png": []byte(text), ".svg": []byte(text)}); err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if seen[c.base] != "" {
				t.Errorf("%s was given out twice", c.base)
			}
			seen[c.base] = text
		})
	}
	wg.Wait()
	for base, text := range seen {
		for _, ending := range []string{".png", ".svg"} {
			if data, err := stores[0].read(stores[0].path(base + ending)); err != nil || string(data) != text {
				t.Errorf("%s%s is mixed up: %d bytes, %v", base, ending, len(data), err)
			}
		}
	}
	if len(seen) != 20 {
		t.Errorf("%d names for 20 calls", len(seen))
	}
	if locks, _ := filepath.Glob(filepath.Join(stores[0].index, "*.lock")); len(locks) > 0 {
		t.Errorf("locks are left: %v", locks)
	}
}

func TestStaleLock(t *testing.T) {
	t.Parallel()
	s := tempStore(t)
	lock := filepath.Join(s.index, "web.lock")
	must(t, os.WriteFile(lock, nil, 0o600))
	if got := put(t, s, "web", true, map[string]string{".svg": "x"}); got != "web-2" {
		t.Errorf("a locked name was used: %s", got)
	}
	old := time.Now().Add(-2 * staleLock)
	must(t, os.Chtimes(lock, old, old))
	if got := put(t, s, "web", true, map[string]string{".svg": "x"}); got != "web" {
		t.Errorf("a stale lock was kept: %s", got)
	}
}

func TestReadLimit(t *testing.T) {
	t.Parallel()
	s := tempStore(t)
	put(t, s, "big", true, map[string]string{".svg": string(bytes.Repeat([]byte("x"), maxFileBytes+1))})
	if _, err := s.read(s.path("big.svg")); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("read = %v", err)
	}
}

func TestResolver(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the paths are those of Unix")
	}
	launch := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(launch, "github.com", "org"), 0o700))
	r := resolver{launch: launch, home: "/home/me"}
	for in, want := range map[string]string{
		"": "", "tf": launch + "/tf", "./tf": launch + "/tf", "../x": filepath.Dir(launch) + "/x", "/abs/../tf": "/tf", "~/tf": "/home/me/tf",
		" plan.json ": launch + "/plan.json",
	} {
		if got := r.file(in); got != want {
			t.Errorf("file(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"https://github.com/org/repo//examples": "https://github.com/org/repo//examples",
		"git@github.com:org/repo.git":           "git@github.com:org/repo.git",
		"git::ssh://git@host/x.git?ref=v1":      "git::ssh://git@host/x.git?ref=v1",
		"gitlab.com/org/repo":                   "gitlab.com/org/repo",
		"github.com/org":                        launch + "/github.com/org", // it exists
		"infra/prod":                            launch + "/infra/prod",     // a typo is not sent to a registry
		"./infra":                               launch + "/infra",
		"../a.b/c":                              filepath.Dir(launch) + "/a.b/c",
		"web.tvg.json":                          launch + "/web.tvg.json",
	} {
		if got := r.source(in); got != want {
			t.Errorf("source(%q) = %q, want %q", in, got, want)
		}
	}
}
