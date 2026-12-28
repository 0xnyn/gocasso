package units

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/hclexpr"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func text(f Fed) string {
	var parts []string
	for _, o := range f.Outputs {
		s := fmt.Sprintf("%s.%s%s:%d", o.Dependency, o.Name, o.Path, o.Line)
		if o.Assumed {
			s += "?"
		}
		parts = append(parts, s)
	}
	for _, u := range f.Unnamed {
		parts = append(parts, u+".*")
	}
	if len(f.Open) > 0 {
		parts = append(parts, "OPEN")
	}
	return strings.Join(parts, " ")
}

const app = `include "root" {
  path = find_in_parent_folders("root.hcl")
}
include "common" {
  path   = "${get_terragrunt_dir()}/../common.hcl"
  expose = true
}
dependency "vpc" {
  config_path = "../vpc"
}
dependency "data-stores" {
  config_path = find_in_parent_folders("stores")
  mock_outputs = { "db-id" = "x" }
}
dependency "off" {
  config_path = "../off"
  enabled     = false
}
dependencies {
  paths = ["../redis", "../vpc/terragrunt.hcl"]
}
locals {
  loop   = local.loop
  other  = read_terragrunt_config("x.hcl")
  region = local.other.locals.region
}
inputs = merge(local.other.inputs, dependency.vpc.outputs, {
  plain   = "dependency.vpc.outputs.no"
  id      = dependency.vpc.outputs.id
  hyphen  = dependency.data-stores.outputs.db-id
  # dependency.vpc.outputs.many is not here
  many    = "${dependency.vpc.outputs.many}-${dependency.data-stores.outputs["odd key"].x[0]}"
  nested  = { a = [dependency.vpc.outputs.a], b = { c = dependency.vpc.outputs.c } }
  name    = dependency.vpc.outputs[local.region]
  loop    = local.loop
  region  = local.region
  shared  = include.common.inputs.shared
  through = include.common.dependency.vpc.outputs.t
  opaque  = read_terragrunt_config("y.hcl").inputs.z
  whole   = dependency.data-stores.outputs
})
`

func TestRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"root.hcl": "inputs = {\n  from_root = 1\n}\n", "live/stores/x": "", "live/redis/x": "",
		"live/app/terragrunt.hcl": app,
		"live/common.hcl": `dependency "vpc" {
  config_path = "../replaced"
}
dependency "extra" {
  config_path = "../extra"
}
inputs = {
  shared = dependency.extra.outputs.s
  id     = dependency.extra.outputs.replaced
  only   = dependency.extra.outputs.only
}
`,
	})
	c, err := Read(filepath.Join(root, "live", "app"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Problems) > 0 {
		t.Error(c.Problems)
	}
	for _, x := range []struct{ input, path, want string }{
		{"plain", "", ""},
		{"id", "", "vpc.id:29"},
		{"hyphen", "", "data-stores.db-id:30"},
		{"many", "", `vpc.many:32 data-stores.odd key.x[0]:32`},
		{"nested", "", "vpc.a:33 vpc.c:33"},
		{"nested", ".b.c.d", "vpc.c.d:33"},
		{"nested", ".b", "vpc.c:33"},
		{"name", "", "vpc.*"},
		{"loop", "", ""},
		{"region", "", ""},
		{"shared", "", "extra.s:8"},
		{"through", "", "vpc.t:38"},
		{"opaque", "", "OPEN"},
		{"whole", "", "data-stores.*"},
		{"whole", ".x", "data-stores.x:40?"},
		// Not in the object: an output of vpc of this name, or an input of x.hcl.
		{"unset", "", "vpc.unset:27? OPEN"},
		// In the included file only, but the unit may have it, too.
		{"only", "", "vpc.only:27? extra.only:10 OPEN"},
		{"from_root", "", "vpc.from_root:27? OPEN"},
	} {
		var path hclexpr.Path
		if x.path != "" {
			r, _ := hclexpr.ParseRef("x" + x.path)
			path = r.Path
		}
		if got := text(c.Feed(x.input, path)); got != x.want {
			t.Errorf("%s%s: %q, want %q", x.input, x.path, got, x.want)
		}
	}
	var got []string
	for _, d := range c.Dependencies {
		rel, _ := filepath.Rel(root, d.Dir)
		got = append(got, fmt.Sprintf("%s=%s mocks:%v%v", d.Name, filepath.ToSlash(rel), d.Mocks, d.MockNames))
	}
	want := []string{"vpc=live/vpc mocks:false[]", "extra=live/extra mocks:false[]", "data-stores=live/stores mocks:true[db-id]"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if len(c.Paths) != 2 || filepath.Base(c.Paths[0]) != "redis" || filepath.Base(c.Paths[1]) != "vpc" {
		t.Error(c.Paths)
	}
}

// What cannot be evaluated is reported and not guessed.
func TestNotEvaluated(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"terragrunt.hcl": "locals {}\n",
		"a/terragrunt.hcl": `include {
  path = find_in_parent_folders()
}
include "gone" {
  path = find_in_parent_folders("gone.hcl")
}
terraform {
  source = "git::https://example.com/x.git//y"
}
dependency "env" {
  config_path = get_env("WHERE")
}
dependency "computed" {
  config_path = "${dirname(find_in_parent_folders())}/b"
}
inputs = {
  x = dependency.env.outputs.x
}
`,
		"b/terragrunt.hcl": "", "b/main.tf": "", "c/terragrunt.hcl": "inputs = {", "d/terragrunt.hcl": "",
		"a/.terragrunt-cache/z/terragrunt.hcl": "", "a/.terragrunt-cache/z/main.tf": "",
	})
	found, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, u := range found {
		names = append(names, filepath.Base(u.Dir))
	}
	// The root file is only included, and d has no code.
	if !slices.Equal(names, []string{"a", "b", "c"}) || found[2].Err == nil || found[0].Err != nil {
		t.Fatal(names, found)
	}
	c := found[0].Config
	if len(c.Problems) != 3 || c.Includes[0].File != filepath.Join(root, ConfigName) || c.Includes[1].File != "" {
		t.Error(c.Problems, c.Includes)
	}
	for _, name := range []string{"env", "computed"} {
		if d, ok := c.Dependency(name); !ok || d.Dir != "" || d.Problem == "" {
			t.Errorf("%+v", d)
		}
	}
	if !c.HasSource || c.SourceDir != "" {
		t.Error(c.SourceDir)
	}
	if got := text(c.Feed("x", nil)); got != "env.x:17" {
		t.Error(got)
	}
}

func TestMergeStrategies(t *testing.T) {
	for strategy, want := range map[string]string{"": "a.child:9", "shallow": "a.child:9", "no_merge": "a.child:9", "deep": "a.child:9 a.parent:5"} {
		root := t.TempDir()
		write(t, root, map[string]string{
			"p.hcl":            "dependency \"a\" {\n  config_path = \"../a\"\n}\ninputs = {\n  v = dependency.a.outputs.parent\n  w = dependency.a.outputs.w\n}\n",
			"u/terragrunt.hcl": "include \"p\" {\n  path = \"../p.hcl\"\n  merge_strategy = \"" + strategy + "\"\n}\ndependency \"a\" {\n  config_path = \"../a\"\n}\ninputs = {\n  v = dependency.a.outputs.child\n}\n",
		})
		if strategy == "" {
			write(t, root, map[string]string{"u/terragrunt.hcl": "include \"p\" {\n  path = \"../p.hcl\"\n\n}\ndependency \"a\" {\n  config_path = \"../a\"\n}\ninputs = { v = dependency.a.outputs.child }\n"})
			want = "a.child:8"
		}
		c, err := Read(filepath.Join(root, "u"))
		if err != nil {
			t.Fatal(err)
		}
		if got := text(c.Feed("v", nil)); got != want {
			t.Errorf("%q: %s, want %s", strategy, got, want)
		}
		w := "a.w:6"
		if strategy == "no_merge" {
			w = ""
		}
		if got := text(c.Feed("w", nil)); got != w {
			t.Errorf("%q: %s, want %s", strategy, got, w)
		}
	}
}
