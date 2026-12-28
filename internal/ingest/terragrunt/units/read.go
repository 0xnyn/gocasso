package units

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/hclexpr"
)

// ConfigName is the name of a unit's configuration file.
const ConfigName = "terragrunt.hcl"

// Dependency is a dependency block.
type Dependency struct {
	Name string
	// Dir is the folder of the unit it names, absolute. It is "" if the path
	// cannot be told without evaluating it; Problem then says why.
	Dir     string
	Problem string
	// Mocks says whether the block has mock_outputs, and MockNames which outputs
	// they stand for. MocksOpen is set if there may be more than those.
	Mocks     bool
	MockNames []string
	MocksOpen bool
	// SkipOutputs is set if the block asks for no outputs at all.
	SkipOutputs bool
	// File is the file with the block: that of the unit, or one it includes.
	File string
}

// Include is a file that a unit includes.
type Include struct {
	Label string
	// File is its path, absolute, or "" if that cannot be told.
	File    string
	Problem string
}

// Config is the configuration of one unit, with what it includes.
type Config struct {
	Dir          string
	Includes     []Include
	Dependencies []Dependency
	// Paths are the folders in the "dependencies" block. Only the order of runs
	// follows from them. A path that cannot be told is in Problems.
	Paths []string
	// HasSource says whether there is a terraform block with a source, and
	// SourceDir is the folder that it names, if that is a local one that exists.
	HasSource bool
	SourceDir string
	// Problems say what could not be followed.
	Problems []string

	own      *file
	included []*file
}

// file is one parsed configuration file.
type file struct {
	path     string
	label    string // of the include
	text     string
	locals   map[string]*hclexpr.Expr
	inputs   *hclexpr.Expr
	badInput error // the inputs could not be parsed
	strategy string
	parsed   *graph.Dict
}

// Read reads the configuration in the folder of a unit.
func Read(dir string) (*Config, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	c := &Config{Dir: dir}
	if c.own, err = readFile(filepath.Join(dir, ConfigName)); err != nil {
		return nil, err
	}
	for _, b := range blocks(c.own.parsed, "include") {
		c.include(b)
	}
	// An included file cannot include others; Terragrunt refuses that.
	for _, f := range append(slices.Clone(c.included), c.own) {
		c.dependencies(f)
		c.source(f)
	}
	return c, nil
}

func readFile(path string) (*file, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the user's configuration
	if err != nil {
		return nil, err
	}
	f := &file{path: path, text: strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data)), locals: map[string]*hclexpr.Expr{}}
	if f.parsed, err = pyhcl2.Parse(f.text); err != nil {
		reason, _, _ := strings.Cut(err.Error(), "\n")
		return nil, fmt.Errorf("%s: %s", path, reason)
	}
	for _, b := range blocks(f.parsed, "locals") {
		for name, v := range b.body.All() {
			if e, err := hclexpr.FromValue(v); err == nil {
				f.locals[name] = e
			}
		}
	}
	if v := f.parsed.Get("inputs"); v != nil {
		f.inputs, f.badInput = hclexpr.FromValue(v)
	}
	return f, nil
}

// block is a block with its label, if any.
type block struct {
	label string
	body  *graph.Dict
}

// blocks returns the blocks of a type. In the parser's result a label is one
// more dict around the attributes.
func blocks(d *graph.Dict, kind string) []block {
	list := d.GetList(kind)
	if list == nil {
		return nil
	}
	labelled := kind == "dependency" || kind == "include"
	var found []block
	for _, v := range list.Items {
		body, _ := v.(*graph.Dict)
		if kind == "include" && body.Has("path") {
			if _, isBlock := body.Get("path").(*graph.Dict); !isBlock {
				found = append(found, block{body: body})
				continue
			}
		}
		if !labelled {
			found = append(found, block{body: body})
			continue
		}
		for label := range body.All() {
			if inner := body.GetDict(label); inner != nil {
				found = append(found, block{label, inner})
			}
		}
	}
	return found
}

func (c *Config) problem(format string, args ...any) {
	c.Problems = append(c.Problems, fmt.Sprintf(format, args...))
}

func (c *Config) include(b block) {
	in := Include{Label: b.label}
	path, err := c.evaluate(b.body.Get("path"), nil)
	if err == nil {
		in.File = c.absolute(path)
		var f *file
		if f, err = readFile(in.File); err == nil {
			f.label = b.label
			f.strategy, _ = b.body.GetStr("merge_strategy")
			c.included = append(c.included, f)
		}
	}
	if err != nil {
		in.Problem = err.Error()
		c.problem("include %q is not followed: %v", b.label, err)
	}
	c.Includes = append(c.Includes, in)
}

func (c *Config) absolute(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(c.Dir, path)
}

// dependencies adds the dependencies in a file. Those of the unit's own file
// come last and replace included ones of the same name. Paths in an included
// file start from the unit, too.
func (c *Config) dependencies(f *file) {
	if f.strategy == "no_merge" {
		return
	}
	for _, b := range blocks(f.parsed, "dependency") {
		d := Dependency{Name: b.label, File: f.path}
		if v, ok := b.body.Get("enabled").(graph.Bool); ok && !bool(v) {
			continue
		}
		if path, err := c.evaluate(b.body.Get("config_path"), f); err != nil {
			d.Problem = err.Error()
			c.problem("dependency %q: %v", d.Name, err)
		} else {
			d.Dir = unitDir(c.absolute(path))
		}
		if v, ok := b.body.Get("skip_outputs").(graph.Bool); ok {
			d.SkipOutputs = bool(v)
		}
		if v := b.body.Get("mock_outputs"); v != nil {
			d.Mocks = true
			e, err := hclexpr.FromValue(v)
			d.MocksOpen = err != nil
			if err == nil {
				var open []*hclexpr.Expr
				d.MockNames, open = e.Keys()
				d.MocksOpen = len(open) > 0
			}
		}
		if i := slices.IndexFunc(c.Dependencies, func(o Dependency) bool { return o.Name == d.Name }); i >= 0 {
			c.Dependencies[i] = d
		} else {
			c.Dependencies = append(c.Dependencies, d)
		}
	}
	for _, b := range blocks(f.parsed, "dependencies") {
		list := b.body.GetList("paths")
		if list == nil {
			c.problem("the paths in the dependencies block of %s are not a list that can be read", f.path)
			continue
		}
		for _, v := range list.Items {
			path, err := c.evaluate(v, f)
			if err != nil {
				c.problem("a path in the dependencies block of %s: %v", f.path, err)
				continue
			}
			if dir := unitDir(c.absolute(path)); !slices.Contains(c.Paths, dir) {
				c.Paths = append(c.Paths, dir)
			}
		}
	}
}

// unitDir returns the folder of a unit: a path can also name its file.
func unitDir(path string) string {
	if filepath.Base(path) == ConfigName {
		return filepath.Dir(path)
	}
	return path
}

// source finds the folder of a local module: source = "../modules//vpc".
func (c *Config) source(f *file) {
	for _, b := range blocks(f.parsed, "terraform") {
		v := b.body.Get("source")
		if v == nil {
			continue
		}
		c.HasSource, c.SourceDir = true, ""
		path, err := c.evaluate(v, f)
		if err != nil || strings.Contains(path, "://") || strings.Contains(path, "::") ||
			!strings.HasPrefix(path, ".") && !filepath.IsAbs(path) {
			continue
		}
		dir := c.absolute(path) // Join also makes one slash of "//"
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			c.SourceDir = dir
		}
	}
}

var errNoText = errors.New("the path is not plain text, and only find_in_parent_folders, " +
	"get_terragrunt_dir and path_relative_to_include are evaluated")

// evaluate returns the text of a path. in is the file it stands in, if that is
// an included one.
func (c *Config) evaluate(v graph.Value, in *file) (string, error) {
	if v == nil {
		return "", errors.New("there is no path")
	}
	e, err := hclexpr.FromValue(v)
	if err != nil {
		return "", err
	}
	return c.text(e, in, 0)
}

func (c *Config) text(e *hclexpr.Expr, in *file, depth int) (string, error) {
	if text, ok := e.Text(); ok {
		return text, nil
	}
	if depth > 20 {
		return "", errNoText
	}
	if r, ok := e.Reference(); ok && r.Root == "local" {
		f := in
		if f == nil {
			f = c.own
		}
		if names := r.Path.Names(1); len(r.Path) == 1 && names != nil && f.locals[names[0]] != nil {
			return c.text(f.locals[names[0]], in, depth+1)
		}
	}
	if parts := e.Parts(); parts != nil {
		var b strings.Builder
		for _, p := range parts {
			text, err := c.text(p, in, depth+1)
			if err != nil {
				return "", err
			}
			b.WriteString(text)
		}
		return b.String(), nil
	}
	name, args, ok := e.Call()
	if !ok {
		return "", errNoText
	}
	texts := make([]string, len(args))
	for i, a := range args {
		var err error
		if texts[i], err = c.text(a, in, depth+1); err != nil {
			return "", err
		}
	}
	switch {
	case name == "get_terragrunt_dir" && len(args) == 0:
		return c.Dir, nil
	case name == "find_in_parent_folders" && len(args) <= 2:
		return c.findInParents(texts)
	case name == "path_relative_to_include" && len(args) == 0 && in != nil && in != c.own && len(c.Includes) < 2:
		rel, err := filepath.Rel(filepath.Dir(in.path), c.Dir)
		return filepath.ToSlash(rel), err
	case name == "path_relative_to_include" && len(args) == 0 && len(c.Includes) == 0:
		return ".", nil
	}
	return "", errNoText
}

// findInParents looks for a file or folder in the folders above the unit.
func (c *Config) findInParents(args []string) (string, error) {
	name := ConfigName
	if len(args) > 0 {
		name = args[0]
	}
	for dir := filepath.Dir(c.Dir); ; dir = filepath.Dir(dir) {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	if len(args) == 2 {
		return args[1], nil
	}
	return "", fmt.Errorf("there is no %s in the folders above %s", name, c.Dir)
}

// Dependency returns the dependency block with a name.
func (c *Config) Dependency(name string) (Dependency, bool) {
	i := slices.IndexFunc(c.Dependencies, func(d Dependency) bool { return d.Name == name })
	if i < 0 {
		return Dependency{}, false
	}
	return c.Dependencies[i], true
}
