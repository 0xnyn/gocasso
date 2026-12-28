package sourcetest

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/interp"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source"
	"github.com/0xnyn/gocasso/internal/ingest/source/getter"
)

// project is a line of testdata/hcl/projects.jsonl.gz, which
// tools/fixtures/source/projects.py makes.
type project struct {
	Name, Golden string
	Files        map[string]string
	Dir          string // instead of Files
	Args         struct {
		Source, Varfile []string
		Annotate, Cwd   string
		InitDir         string `json:"init_dir"`
		DataDir         string `json:"data_dir"`
		Home            map[string]string
	}
	TFData, After json.RawMessage
	Warnings      int
	Error         string
}

// eachProject calls f for one project after the other, so that only one is in
// memory: with real modules a line can have many megabytes.
func eachProject(t *testing.T, file string, f func(project)) {
	t.Helper()
	in, err := os.Open(filepath.Clean(file)) //nolint:gosec // G703: whoever runs the test chooses
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	z, err := gzip.NewReader(in)
	if err != nil {
		t.Fatal(err)
	}
	lines := json.NewDecoder(z)
	for {
		var p project
		if err := lines.Decode(&p); errors.Is(err, io.EOF) {
			return
		} else if err != nil {
			t.Fatal(err)
		}
		f(p)
	}
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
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

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

// web answers like the registry in projects.py.
func web(r *http.Request) *http.Response {
	w := httptest.NewRecorder()
	if strings.HasSuffix(r.URL.Path, "/.well-known/terraform.json") {
		fmt.Fprint(w, `{"modules.v1": "/v1/modules/"}`)
		return w.Result()
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/modules/"), "/")
	if len(parts) != 3 {
		fmt.Fprint(w, `{}`)
		return w.Result()
	}
	//nolint:gosec // G705: nobody shows this in a browser
	fmt.Fprintf(w, `{"source": "https://github.com/%s/terraform-%s-%s"}`, parts[0], parts[2], parts[1])
	return w.Result()
}

// result is what Read made of a project, with the paths of this run replaced.
type result struct {
	*source.Result
	root, home string
	err        error
}

func (r result) tidy(v graph.Value) *graph.Dict {
	text := string(graph.EncodeJSON(v, graph.JSONFormat{Unicode: true}))
	text = strings.NewReplacer(r.home+"/cache", "<CACHE>", r.home, "<HOME>", r.root, "<ROOT>").Replace(text)
	d, err := graph.DecodeJSON([]byte(text))
	if err != nil {
		panic(err)
	}
	return d.(*graph.Dict)
}

func isDir(p string) bool {
	info, err := os.Stat(p) //nolint:gosec // G703: whoever runs the test chooses
	return err == nil && info.IsDir()
}

// read runs the port as projects.py runs the reference. Repositories are copies
// of a folder in store, or of the module.
func read(t *testing.T, p project, store string, module map[string]string) result {
	t.Helper()
	root := p.Dir
	if root == "" {
		var err error
		if root, err = filepath.EvalSymlinks(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, root, p.Files)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, home, p.Args.Home)
	root, home = filepath.ToSlash(root), filepath.ToSlash(home)
	fill := func(s string) string { return strings.ReplaceAll(s, "<ROOT>", root) }
	fillAll := func(list []string) []string {
		var filled []string
		for _, s := range list {
			filled = append(filled, fill(s))
		}
		return filled
	}
	g := &getter.Getter{CacheDir: filepath.Join(home, "cache"), Client: &http.Client{Transport: transport(web)}}
	g.Clone = func(_ context.Context, url, _, dir string) error {
		from := filepath.Join(store, strings.TrimSuffix(path.Base(url), ".git"))
		if store != "" && isDir(from) {
			return os.CopyFS(dir, os.DirFS(from))
		}
		writeFiles(t, dir, module)
		return nil
	}
	sources := fillAll(p.Args.Source)
	if sources == nil {
		sources = []string{root}
	}
	r, err := source.Read(t.Context(), sources, source.Options{
		WorkDir: filepath.Join(root, p.Args.Cwd), HomeDir: home,
		VarFiles: fillAll(p.Args.Varfile), Annotations: fill(p.Args.Annotate),
		InitDir: fill(p.Args.InitDir), DataDir: fill(p.Args.DataDir),
		Getter: g, YAML: annot.DecodeYAML,
	})
	return result{r, root, home, err}
}

// check compares with the reference, keys in order included.
func check(t *testing.T, p project, r result) {
	t.Helper()
	if p.Error != "" || r.err != nil {
		if p.Error == "" || r.err == nil {
			t.Errorf("error %v, the reference: %q", r.err, p.Error)
		}
		return
	}
	got := r.tidy(r.TFData)
	equalDicts(t, "tfdata", got, decode(t, p.TFData))
	r.Warnings = slices.DeleteFunc(r.Warnings, func(w string) bool {
		return strings.HasPrefix(w, "cannot use ") // the reference says nothing of a broken modules.json
	})
	if len(r.Warnings) != p.Warnings {
		t.Errorf("%d warnings, the reference has %d: %q", len(r.Warnings), p.Warnings, r.Warnings)
	}
}

func decode(t *testing.T, data []byte) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		t.Fatalf("not an object: %.80s", data)
	}
	return d
}

func equalDicts(t *testing.T, what string, got, want *graph.Dict) {
	t.Helper()
	if g, w := got.Keys(), want.Keys(); !slices.Equal(g, w) {
		t.Errorf("%s has the keys\n     %q\nwant %q", what, g, w)
	}
	for key, w := range want.All() {
		if g := got.Get(key); encode(g) != encode(w) {
			t.Errorf("%s[%q] differs:\n got %.1500s\nwant %.1500s", what, key, encode(g), encode(w))
		}
	}
}

func encode(v graph.Value) string {
	return string(graph.EncodeJSON(v, graph.JSONFormat{Unicode: true}))
}

func recorded(t *testing.T) (module map[string]string, projects []project) {
	t.Helper()
	eachProject(t, "../../../../testdata/hcl/projects.jsonl.gz", func(p project) { projects = append(projects, p) })
	return projects[0].Files, projects[1:]
}

// TestProjects compares all keys that Read yields with those of the reference,
// on its own test projects and on small ones for each rule.
func TestProjects(t *testing.T) {
	module, projects := recorded(t)
	if len(projects) == 0 {
		t.Fatal("no projects")
	}
	for _, p := range projects {
		t.Run(p.Name, func(t *testing.T) { check(t, p, read(t, p, "", module)) })
	}
}

// TestGoldenSources reads the source of each golden case and runs the first two
// enrichment steps on it with the case's base graph and plan. The state after
// them must be that of the reference.
func TestGoldenSources(t *testing.T) {
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*paritytest.Case{}
	for _, c := range cases {
		byName[c.Name] = c
	}
	module, projects := recorded(t)
	n := 0
	for _, p := range projects {
		if p.Golden == "" {
			continue
		}
		n++
		t.Run(p.Golden, func(t *testing.T) {
			r := read(t, p, "", module)
			if r.err != nil {
				t.Fatal(r.err)
			}
			dump, err := byName[p.Golden].Dump()
			if err != nil {
				t.Fatal(err)
			}
			st := fresh(t, dump, r)
			env, err := enrich.NewEnv(st)
			if err != nil {
				t.Fatal(err)
			}
			for _, step := range []enrich.Step{interp.PrefixModuleNames, interp.ResolveAllVariables} {
				if err := step(t.Context(), st, env); err != nil {
					t.Fatal(err)
				}
			}
			after := r.tidy(st.Dict())
			want := decode(t, p.After)
			attributes, differ := 0, 0
			for key, w := range want.All() {
				g := after.Get(key)
				if !graph.PyEqual(g, w) {
					t.Errorf("after step 2, %s differs:\n got %.1500s\nwant %.1500s", key, encode(g), encode(w))
				}
				if key == "meta_data" {
					for node, v := range w.(*graph.Dict).All() {
						for name, v := range enrich.AsMetadata(v).All() {
							attributes++
							if !graph.PyEqual(v, after.GetDict(key).GetDict(node).Get(name)) {
								differ++
							}
						}
					}
				}
			}
			t.Logf("%d files, %d attributes, %d differ", len(r.Files), attributes, differ)
		})
	}
	if n != 35 {
		t.Errorf("%d golden cases with source, want 35", n)
	}
}

// fresh makes the state of a run that starts from the plan of a dump and from
// source that was just read.
func fresh(t *testing.T, dump *graph.Dict, r result) *enrich.State {
	t.Helper()
	d := &graph.Dict{}
	for key, v := range dump.All() {
		if !strings.HasPrefix(key, "all_") && !r.TFData.Has(key) {
			d.Set(key, graph.DeepCopy(v))
		}
	}
	d.Set("graphdict", graph.DeepCopy(dump.Get("original_graphdict")))
	d.Set("meta_data", graph.DeepCopy(dump.Get("original_metadata")))
	d.Set("codepath", graph.Str(r.root))
	for key, v := range r.TFData.All() {
		d.Set(key, v)
	}
	st, err := enrich.FromDict(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DetectProvider(); err != nil {
		t.Fatal(err)
	}
	return st
}

// TestAgentcoreAsRecorded: this case was recorded by upstream with the same
// python-hcl2, so its tfdata.json itself must come out.
func TestAgentcoreAsRecorded(t *testing.T) {
	module, projects := recorded(t)
	for _, p := range projects {
		if p.Golden != "aws/agentcore" {
			continue
		}
		r := read(t, p, "", module)
		if r.err != nil {
			t.Fatal(r.err)
		}
		data, err := os.ReadFile("../../../../testdata/golden/aws/agentcore/input.tfdata.json")
		if err != nil {
			t.Fatal(err)
		}
		dump := decode(t, data)
		root, _, _ := strings.Cut(r.Files[0], "/main.tf")
		text := strings.ReplaceAll(encode(r.TFData), root, "/project")
		for key, v := range decode(t, []byte(text)).All() {
			if want := dump.Get(key); encode(v) != encode(want) {
				t.Errorf("%s differs:\n got %.600s\nwant %.600s", key, encode(v), encode(want))
			}
		}
		return
	}
	t.Fatal("no such project")
}
