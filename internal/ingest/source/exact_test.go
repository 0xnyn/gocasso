package source

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/getter"
)

// readBoth reads folders as the reference does and with corrections.
func readBoth(t *testing.T, sources []string, opt Options, exact Exact) (upstream, corrected *Result) {
	t.Helper()
	for _, e := range []Exact{{}, exact} {
		opt.Exact = e
		r, err := Read(t.Context(), sources, opt)
		if err != nil {
			t.Fatal(err)
		}
		if upstream == nil {
			upstream = r
		} else {
			corrected = r
		}
	}
	if len(upstream.Corrected) > 0 {
		t.Errorf("without corrections: %v", upstream.Corrected)
	}
	return upstream, corrected
}

// cached is a getter that has no network: modules come from modules.json.
func cached(t *testing.T) *getter.Getter {
	t.Helper()
	return &getter.Getter{CacheDir: t.TempDir(), Exact: true, Client: &http.Client{Transport: noNetwork{}}}
}

type noNetwork struct{}

func (noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no network")
}

func relative(t *testing.T, dir string, files []string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files {
		name, err := filepath.Rel(dir, strings.Replace(file, filepath.ToSlash(resolved), dir, 1))
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, filepath.ToSlash(name))
	}
	return strings.Join(names, " ")
}

// KW-69: what the user names wins, and only variable files of the source count.
func TestVariableFileOrder(t *testing.T) {
	t.Parallel()
	dir := folder(t, map[string]string{
		"main.tf": "module \"m\" {\n  source = \"./m\"\n}\n", "terraform.tfvars": "size = 1\nzone = \"a\"\n",
		"b.auto.tfvars": "size = 2\n", "mine.tfvars": "size = 3\n",
		"m/main.tf": "locals {}\n", "m/terraform.tfvars": "size = 4\nzone = \"m\"\n",
	})
	upstream, corrected := readBoth(t, []string{dir}, Options{VarFiles: []string{filepath.Join(dir, "mine.tfvars")}}, Exact{VarFileOrder: true})
	for want, r := range map[string]*Result{"{'size': 4, 'zone': 'm'}": upstream, "{'size': 3, 'zone': 'a'}": corrected} {
		if got := graph.PyRepr(r.TFData.Get("varfile_values")); strings.ReplaceAll(got, `"`, "") != want {
			t.Errorf("values %s, want %s", got, want)
		}
	}
	if !slices.Equal(corrected.Corrected, []int{69}) {
		t.Errorf("corrected %v", corrected.Corrected)
	}
}

// KW-189: code is no variable file.
func TestCodeIsNoVariableFile(t *testing.T) {
	t.Parallel()
	dir := folder(t, map[string]string{"main.tf": "variable \"size\" {\n  default = 1\n}\n"})
	upstream, corrected := readBoth(t, []string{dir}, Options{}, Exact{NoVarBlocks: true})
	if n := len(upstream.TFData.GetList("varfile_list").Items); n != 1 {
		t.Errorf("the reference has %d", n)
	}
	if n := len(corrected.TFData.GetList("varfile_list").Items); n != 0 || corrected.TFData.GetDict("varfile_values").Len() != 0 {
		t.Errorf("%d files, values %s", n, graph.PyRepr(corrected.TFData.Get("varfile_values")))
	}
}

// KW-188: each of several sources has its modules.
func TestModulesOfAllSources(t *testing.T) {
	t.Parallel()
	dir := folder(t, map[string]string{
		"a/main.tf": "module \"x\" {\n  source = \"./x\"\n}\n", "a/x/main.tf": "locals {}\n",
		"b/main.tf": "module \"y\" {\n  source = \"./y\"\n}\n", "b/y/main.tf": "locals {}\n",
	})
	upstream, corrected := readBoth(t, []string{filepath.Join(dir, "a"), filepath.Join(dir, "b")}, Options{}, Exact{AllSources: true})
	if got := upstream.TFData.GetDict("module_source_dict").Keys(); !slices.Equal(got, []string{"y"}) {
		t.Errorf("the reference has %v", got)
	}
	if got := corrected.TFData.GetDict("module_source_dict").Keys(); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("modules %v", got)
	}
}

// KW-190: JSON and OpenTofu files are read, and override files override.
func TestAllKindsOfFiles(t *testing.T) {
	t.Parallel()
	dir := folder(t, map[string]string{
		"main.tf": "resource \"aws_instance\" \"web\" {\n  ami = \"a\"\n  instance_type = \"small\"\n  ebs {\n    size = 1\n  }\n}\n" +
			"locals {\n  n = 1\n}\n",
		"a_override.tf": "resource \"aws_instance\" \"web\" {\n  instance_type = \"large\"\n  ebs {\n    size = 2\n  }\n}\n",
		"override.tf":   "locals {\n  n = 2\n}\n",
		"more.tf.json": `{"resource": {"aws_sqs_queue": {"q": {"name": "${local.n}", "redrive": [{"x": 1}]}}},
			"module": [{"m": {"source": "./m"}}], "variable": {"v": {"default": 1}}}`,
		"m/main.tf": "output \"o\" {\n  value = 1\n}\n",
		"extra.tf":  "locals {\n  from = \"tf\"\n}\n", "extra.tofu": "locals {\n  from = \"tofu\"\n}\n",
		"only.tofu": "output \"only\" {\n  value = 1\n}\n",
	})
	upstream, corrected := readBoth(t, []string{dir}, Options{}, Exact{AllFiles: true})
	if got := relative(t, dir, upstream.Files); got != "a_override.tf extra.tf main.tf override.tf" {
		t.Errorf("the reference reads %s", got)
	}
	if got := relative(t, dir, corrected.Files); got != "a_override.tf extra.tf main.tf more.tf.json only.tofu override.tf m/main.tf" {
		t.Errorf("reads %s", got)
	}
	resources := corrected.TFData.GetDict("all_resource")
	const web = "[{'aws_instance': {'web': {'ami': 'a', 'instance_type': 'large', 'ebs': [{'size': 2}]}}}]"
	const queue = "[{'aws_sqs_queue': {'q': {'name': '${local.n}', 'redrive': [{'x': 1}]}}}]"
	for file, want := range map[string]string{"main.tf": web, "more.tf.json": queue, "a_override.tf": "None"} {
		if got := graph.PyRepr(resources.Get(joinPath(dir, file))); got != want {
			t.Errorf("%s: %s\nwant %s", file, got, want)
		}
	}
	if got := graph.PyRepr(corrected.TFData.GetDict("all_locals").Get(joinPath(dir, "main.tf"))); got != "[{'n': 2}]" {
		t.Errorf("locals %s", got)
	}
	if !corrected.TFData.GetDict("module_source_dict").Has("m") {
		t.Error("the module that the JSON file calls is missing")
	}

	_, tofu := readBoth(t, []string{dir}, Options{}, Exact{AllFiles: true, Tofu: true})
	if got := relative(t, dir, tofu.Files); got != "a_override.tf extra.tofu main.tf more.tf.json only.tofu override.tf m/main.tf" {
		t.Errorf("with OpenTofu, reads %s", got)
	}
	broken := folder(t, map[string]string{"main.tf": "locals {}\n", "x.tf.json": "{"})
	if _, r := readBoth(t, []string{broken}, Options{}, Exact{AllFiles: true}); len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "x.tf.json") {
		t.Errorf("warnings %q", r.Warnings)
	}
}

// KW-191: a module of a module is not taken for one of the root module with the
// same name, and ~/.terraform is no place for modules.
func TestModulePaths(t *testing.T) {
	t.Parallel()
	const registry = "source = \"o/%s/aws\"\n}\n"
	call := func(name, source string) string {
		return "module \"" + name + "\" {\n" + strings.Replace(registry, "%s", source, 1)
	}
	dir := folder(t, map[string]string{
		"main.tf": call("net", "rootnet") + call("app", "app"),
		".terraform/modules/modules.json": `{"Modules": [{"Key": "", "Dir": "."}, {"Key": "net", "Dir": ".terraform/modules/net"},
			{"Key": "app", "Dir": ".terraform/modules/app"}, {"Key": "app.net", "Dir": ".terraform/modules/app.net"}]}`,
		".terraform/modules/net/main.tf":     "output \"which\" {\n  value = \"root\"\n}\n",
		".terraform/modules/app/main.tf":     call("net", "innernet"),
		".terraform/modules/app.net/main.tf": "output \"which\" {\n  value = \"inner\"\n}\n",
	})
	home := folder(t, map[string]string{".terraform/modules/app/main.tf": "output \"which\" {\n  value = \"home\"\n}\n"})
	outputs := func(r *Result) string { return graph.PyRepr(r.TFData.Get("all_output")) }
	upstream, corrected := readBoth(t, []string{dir}, Options{HomeDir: home, Getter: cached(t)}, Exact{ModulePaths: true})
	if got := outputs(upstream); !strings.Contains(got, "home") || strings.Contains(got, "inner") {
		t.Errorf("the reference reads %s", got)
	}
	if got := outputs(corrected); strings.Contains(got, "home") || !strings.Contains(got, "root") || !strings.Contains(got, "inner") {
		t.Errorf("reads %s", got)
	}
	if !slices.Contains(corrected.Corrected, 191) {
		t.Errorf("corrected %v", corrected.Corrected)
	}
}

// On Windows the folders of modules have a drive. The rules for them are the same
// on every system, so this needs no Windows.
func TestFoldersWithADrive(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]string{
		{`C:\repo\live`, "../mod", "C:/repo/mod"}, {"C:/repo/live", "./mod/a", "C:/repo/live/mod/a"}, {"/repo/live", "../mod", "/repo/mod"},
	} {
		if got := localModule(c[0], c[1]); got != c[2] {
			t.Errorf("%s from %s: %s, want %s", c[1], c[0], got, c[2])
		}
	}
	if got := joinPath("live", `C:\data\modules`); got != `C:\data\modules` {
		t.Errorf("an absolute path was joined: %s", got)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, ".terraform", "modules", "modules.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"Modules": [{"Key": "a", "Dir": "C:\\repo\\mod"}, {"Key": "b", "Dir": "C:/repo/mod"}, {"Key": "c", "Dir": "../mod"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := (&reader{}).terraformModules(filepath.ToSlash(dir))
	if got["a"] != "C:/repo/mod" || got["b"] != "C:/repo/mod" || strings.Contains(got["c"], "..") {
		t.Errorf("folders %v", got)
	}
}
