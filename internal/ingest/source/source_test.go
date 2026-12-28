package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/getter"
)

// How Read compares with the reference is tested in package sourcetest. These
// are the things that no comparison shows.

// folder makes a folder with files. Its name is as Read writes it: with slashes, and
// on Windows in the long form.
func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		long, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		dir = filepath.ToSlash(long)
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestErrors(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	local := folder(t, map[string]string{"main.tf": "locals {}\n"})
	for name, c := range map[string]struct {
		ctx     context.Context
		sources []string
		opt     Options
		want    string
	}{
		"no source":  {want: "no source"},
		"cancelled":  {ctx: canceled, sources: []string{local}, want: "context canceled"},
		"no getter":  {sources: []string{"github.com/o/r"}, want: "fetching is off"},
		"no folder":  {sources: []string{"/gone/away"}, opt: Options{Getter: &getter.Getter{CacheDir: t.TempDir()}}, want: "not a folder that exists"},
		"not UTF-8":  {sources: []string{folder(t, map[string]string{"main.tf": "# \xff\n"})}, want: "not valid UTF-8"},
		"no decoder": {sources: []string{local}, opt: Options{Annotations: filepath.Join(local, "main.tf")}, want: "no YAML decoder"},
		"not a block": {
			sources: []string{folder(t, map[string]string{"main.tf": "module = 1\n"})}, want: "module is an attribute here",
		},
	} {
		if c.ctx == nil {
			c.ctx = t.Context()
		}
		if r, err := Read(c.ctx, c.sources, c.opt); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, %v", name, r, err)
		}
	}
	var none *NoFilesError
	if _, err := Read(t.Context(), []string{t.TempDir()}, Options{}); !errors.As(err, &none) {
		t.Errorf("empty folder: got %v", err)
	}
}

// TestLinkedSource: module folders have their links resolved, files of the root
// do not. The reference does so because it changes into the folder.
func TestLinkedSource(t *testing.T) {
	root, err := filepath.EvalSymlinks(folder(t, map[string]string{
		"p/main.tf": `module "m" { source = "./m" }`, "p/m/main.tf": "locals {}",
	}))
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.ToSlash(root)
	link := root + "/link"
	if err := os.Symlink("p", link); err != nil {
		t.Fatal(err)
	}
	r, err := Read(t.Context(), []string{link}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{link + "/main.tf", root + "/p/m/main.tf"}; !slices.Equal(r.Files, want) {
		t.Errorf("got %q, want %q", r.Files, want)
	}
	if got, _ := r.TFData.GetDict("module_source_dict").GetStr("m"); got != root+"/p/m" {
		t.Errorf("module folder %q", got)
	}
}

// TestRunsAreIndependent: in the reference, annotations of one run stay for the
// next in the same process.
func TestRunsAreIndependent(t *testing.T) {
	yaml := func([]byte) (graph.Value, error) {
		d := &graph.Dict{}
		d.Set("title", graph.Str("x"))
		return d, nil
	}
	with := folder(t, map[string]string{"main.tf": "", "terravision.yml": "title: x", "terravision.ai.yml": "title: x"})
	without := folder(t, map[string]string{"main.tf": "# c\n"})
	for i, dir := range []string{with, without, with} {
		r, err := Read(t.Context(), []string{dir}, Options{WorkDir: t.TempDir(), YAML: yaml})
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"annotations", "ai_annotations"} {
			if got := r.TFData.GetDict(key).Len() > 0; got != (dir == with) {
				t.Errorf("run %d: %s is %v", i, key, r.TFData.Get(key))
			}
		}
		if n := len(r.TFData.GetList("tf_unattached_comments").Items); (n == 1) != (dir == without) {
			t.Errorf("run %d: %d comments", i, n)
		}
	}
}

func TestWarningsNameTheFile(t *testing.T) {
	dir := folder(t, map[string]string{"bad.tf": "a = 1\nb = = 2\n", "ok.tf": "locals {}\n"})
	r, err := Read(t.Context(), []string{dir}, Options{VarFiles: []string{filepath.Join(dir, "gone.tfvars")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Warnings) != 2 || !strings.Contains(r.Warnings[0], "bad.tf (line 2, column 5: unexpected") ||
		!strings.Contains(r.Warnings[1], "gone.tfvars") {
		t.Errorf("got %q", r.Warnings)
	}
}

// gocasso.yml counts like terravision.yml, by its exact name and in the source
// only, and wins over it. So does gocasso.ai.yml.
func TestOwnFileNames(t *testing.T) {
	yaml := func(data []byte) (graph.Value, error) { // "key: value" lines
		d := &graph.Dict{}
		for line := range strings.Lines(string(data)) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			d.Set(key, graph.Str(value))
		}
		return d, nil
	}
	merge := func(source, file *graph.Dict, _ string) (*graph.Dict, error) {
		d := source.DeepCopy()
		for key, v := range file.All() {
			d.Set(key, v)
		}
		return d, nil
	}
	const call = "module \"m\" {\n  source = \"./m\"\n}\n"
	for name, tt := range map[string]struct {
		files map[string]string
		want  string // of title, own, other and the AI's title
		warns int
	}{
		"gocasso.yml":      {map[string]string{"gocasso.yml": "title: g"}, "g   ", 0},
		"terravision.yml":  {map[string]string{"terravision.yml": "title: t"}, "t   ", 0},
		"both":             {map[string]string{"gocasso.yml": "title: g\nown: 1", "terravision.yml": "title: t\nother: 2"}, "g 1 2 ", 1},
		"other names":      {map[string]string{"my-gocasso.yml": "title: g", "gocasso.yaml": "title: g", "old-terravision.yml": "title: t"}, "   ", 0},
		"in a module":      {map[string]string{"main.tf": call, "m/main.tf": "", "m/gocasso.yml": "title: g", "m/gocasso.ai.yml": "title: a"}, "   ", 0},
		"a stack only":     {map[string]string{"gocasso.yml": "stack: x", "terravision.yml": "title: t"}, "t   ", 0},
		"suggestions":      {map[string]string{"gocasso.ai.yml": "title: g"}, "   g", 0},
		"both suggestions": {map[string]string{"gocasso.ai.yml": "title: g", "terravision.ai.yml": "title: t"}, "   g", 0},
	} {
		if _, ok := tt.files["main.tf"]; !ok {
			tt.files["main.tf"] = ""
		}
		r, err := Read(t.Context(), []string{folder(t, tt.files)}, Options{WorkDir: t.TempDir(), YAML: yaml, OwnAnnotations: true, Merge: merge})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, key := range []string{"title", "own", "other"} {
			text, _ := r.TFData.GetDict("annotations").GetStr(key)
			got = append(got, text)
		}
		text, _ := r.TFData.GetDict("ai_annotations").GetStr("title")
		if got := strings.Join(append(got, text), " "); got != tt.want || len(r.Warnings) != tt.warns {
			t.Errorf("%s: %q, want %q; warnings %q", name, got, tt.want, r.Warnings)
		}
	}
	// TerraVision does not know the name.
	r, err := Read(t.Context(), []string{folder(t, map[string]string{"main.tf": "", "gocasso.yml": "title: g"})}, Options{WorkDir: t.TempDir(), YAML: yaml})
	if err != nil || r.TFData.GetDict("annotations").Len() != 0 {
		t.Errorf("used without OwnAnnotations: %v, %v", r, err)
	}
}
