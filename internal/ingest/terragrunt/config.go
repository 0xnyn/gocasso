package terragrunt

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
)

const (
	configName = "terragrunt.hcl"
	cacheName  = ".terragrunt-cache"
)

// Detection is what kind of Terragrunt configuration a folder has.
type Detection struct {
	// Dir is the folder, absolute.
	Dir string
	// Terragrunt is set if the folder or any below it has a terragrunt.hcl.
	Terragrunt bool
	// Units are the folders below Dir with a terragrunt.hcl, sorted. If there
	// are none, Dir itself is the only unit.
	//
	// Upstream quirk (KW-192): if there are any, Dir is not one of them. That is right for
	// a file that the others include, and wrong for a unit with others below.
	Units []string
}

// Multi reports whether there are several units, or one that is not Dir.
func (d Detection) Multi() bool { return len(d.Units) > 0 }

// Detect is detect_terragrunt. A folder that does not exist has no Terragrunt.
// terragrunt.stack.hcl and other names are not looked for, as in the reference.
func Detect(dir string) (Detection, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Detection{}, err
	}
	d := Detection{Dir: dir}
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.Terragrunt = isFile(filepath.Join(dir, configName))
	walk(dir, func(folder string, files map[string]bool) {
		if folder != dir && files[configName] {
			d.Units = append(d.Units, folder)
		}
	}, cacheName)
	slices.Sort(d.Units)
	d.Terragrunt = d.Terragrunt || d.Multi()
	return d, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// walk is os.walk: it visits a folder, then those below it, by name. Links are
// not followed, and what cannot be read is left out.
func walk(dir string, visit func(dir string, files map[string]bool), skip string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	files := map[string]bool{}
	var folders []string
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if e.IsDir() {
			folders = append(folders, path)
			continue
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			files[e.Name()] = true
		}
	}
	visit(dir, files)
	for _, f := range folders {
		if filepath.Base(f) != skip {
			walk(f, visit, skip)
		}
	}
}

// parse reads the terragrunt.hcl of a unit; nil if there is none.
func parse(unit string) (*graph.Dict, error) {
	data, err := os.ReadFile(filepath.Join(unit, configName)) //nolint:gosec // the user's configuration
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // an absent file is not an error here
	}
	if err != nil {
		return nil, err
	}
	return pyhcl2.Parse(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data)))
}

// blocks calls f for each dependency block.
func blocks(parsed *graph.Dict, f func(name string, config *graph.Dict)) {
	list := parsed.GetList("dependency")
	if list == nil {
		return
	}
	for _, v := range list.Items {
		block, _ := v.(*graph.Dict)
		for name, c := range block.All() {
			if config, ok := c.(*graph.Dict); ok {
				f(name, config)
			}
		}
	}
}

func join(unit, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(unit, path)
}

// dependencyDirs is _scan_dependency_dirs: the folders of the units that one
// depends on, as far as they exist.
func dependencyDirs(unit string, warn func(string)) []string {
	dirs := []string{}
	parsed, err := parse(unit)
	if err != nil {
		warn(fmt.Sprintf("Could not parse %s (%v); dependency overrides for this module will be skipped",
			filepath.Join(unit, configName), err))
		return dirs
	}
	blocks(parsed, func(_ string, config *graph.Dict) {
		path, _ := config.GetStr("config_path")
		if path == "" {
			return
		}
		dir := join(unit, path)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			dirs = append(dirs, dir)
		}
	})
	return dirs
}

// dependencies are the links of a unit to others.
type dependencies struct {
	paths  *graph.Map[string]          // name of the dependency block: folder
	inputs *graph.Map[dependencyInput] // name of the input
}

type dependencyInput struct{ dependency, output string }

// Upstream quirk (KW-74): only word characters count, so a dependency called data-stores
// is not found.
var dependencyOutput = regexp.MustCompile(`dependency\.([\pL\pN_]+)\.outputs\.([\pL\pN_]+)`)

// parseDependencies is _parse_tg_dependencies.
//
// Upstream quirk (KW-74): of each input only the first reference counts, and an input
// block that is not a plain object, such as merge(...), has none.
func parseDependencies(unit string, warn func(string)) dependencies {
	d := dependencies{&graph.Map[string]{}, &graph.Map[dependencyInput]{}}
	parsed, err := parse(unit)
	if err != nil {
		warn(fmt.Sprintf("Could not parse %s (%v); cross-module dependency links for this module will be skipped",
			filepath.Join(unit, configName), err))
		return d
	}
	blocks(parsed, func(name string, config *graph.Dict) {
		path, _ := config.GetStr("config_path")
		d.paths.Set(name, join(unit, path))
	})
	inputs := parsed.GetDict("inputs")
	if list := parsed.GetList("inputs"); list != nil && len(list.Items) > 0 {
		inputs, _ = list.Items[0].(*graph.Dict)
	}
	for name, value := range inputs.All() {
		if m := dependencyOutput.FindStringSubmatch(graph.PyStr(value)); m != nil {
			d.inputs.Set(name, dependencyInput{m[1], m[2]})
		}
	}
	return d
}

// unitName is _module_name_from_path: the path from the source to the unit, with
// "_" for "/".
//
// Upstream quirk (KW-192): a/b_c and a_b/c get the same name.
func unitName(source, unit string) string {
	rel, err := filepath.Rel(source, unit)
	if err != nil {
		rel = unit
	}
	return strings.ReplaceAll(filepath.ToSlash(rel), "/", "_")
}
