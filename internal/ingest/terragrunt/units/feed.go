package units

import (
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/hclexpr"
)

// Output is an output of a dependency that goes into an input.
type Output struct {
	Dependency string
	Name       string
	// Path is the part of the output.
	Path hclexpr.Path
	// Assumed is set if the name of the output is not in the file but follows
	// from the use, as with inputs = dependency.vpc.outputs. There may be no such
	// output.
	Assumed bool
	// File and Line are where the reference is; Line is 0 if it was not found.
	File string
	Line int
}

// Fed is what [Config.Feed] finds.
type Fed struct {
	Outputs []Output
	// Unnamed are dependencies that take part with an output that cannot be
	// named: dependency.vpc.outputs[local.name].
	Unnamed []string
	// Open says what could not be followed and may hide other outputs.
	Open []string
}

// Feed returns the outputs that an input variable, or a part of it, comes from.
// A variable that the unit does not set has none.
func (c *Config) Feed(variable string, path hclexpr.Path) Fed {
	t := &tracer{config: c, seen: map[string]bool{}}
	whole := hclexpr.Path{hclexpr.Attr(variable)}.Join(path)
	own := t.input(c.own, whole)
	if own && !slices.ContainsFunc(c.included, func(f *file) bool { return strings.HasPrefix(f.strategy, "deep") }) {
		return t.fed
	}
	from := 0
	for _, f := range c.included {
		if f.strategy == "no_merge" || own && !strings.HasPrefix(f.strategy, "deep") {
			continue
		}
		if t.input(f, whole) {
			from++
		}
	}
	if from > 1 {
		t.open("several included files set %s", variable)
	}
	return t.fed
}

// Input is one input that the files name.
type Input struct {
	Name string
	Fed  Fed
}

// Inputs returns all inputs that are written out in the unit's file and in
// those it includes.
func (c *Config) Inputs() []Input {
	var names []string
	for _, f := range append([]*file{c.own}, c.included...) {
		if f != c.own && f.strategy == "no_merge" {
			continue
		}
		keys, _ := f.inputs.Keys()
		for _, k := range keys {
			if !slices.Contains(names, k) {
				names = append(names, k)
			}
		}
	}
	var inputs []Input
	for _, n := range names {
		inputs = append(inputs, Input{n, c.Feed(n, nil)})
	}
	return inputs
}

type tracer struct {
	config *Config
	fed    Fed
	seen   map[string]bool // ends circles of locals
}

func (t *tracer) open(format string, args ...any) {
	if text := fmt.Sprintf(format, args...); !slices.Contains(t.fed.Open, text) {
		t.fed.Open = append(t.fed.Open, text)
	}
}

// input follows an input in one file and reports whether that sets it.
func (t *tracer) input(f *file, path hclexpr.Path) bool {
	if f.badInput != nil {
		t.open("the inputs of %s: %v", f.path, f.badInput)
		return false
	}
	t.expression(f, f.inputs, path)
	keys, _ := f.inputs.Keys()
	return slices.Contains(keys, path[0].Name)
}

// expression follows a part of an expression that stands in a file.
func (t *tracer) expression(f *file, e *hclexpr.Expr, path hclexpr.Path) {
	e.Select(path, &hclexpr.Visitor{
		Ref: func(r hclexpr.Ref) bool {
			t.reference(f, r)
			return true
		},
		Call: func(name string, _ []*hclexpr.Expr, path hclexpr.Path) bool {
			// The locals of another file cannot hold outputs: Terragrunt knows no
			// dependencies yet when it evaluates locals.
			if name == "read_terragrunt_config" && (len(path) == 0 || path[0].Name != "locals") {
				t.open("read_terragrunt_config in %s", f.path)
				return true
			}
			return false
		},
	})
}

func (t *tracer) reference(f *file, r hclexpr.Ref) {
	id := f.path + "|" + r.String()
	if t.seen[id] {
		return
	}
	t.seen[id] = true
	switch r.Root {
	case "dependency":
		t.dependency(f, r)
	case "local":
		t.local(f, r.Path)
	case "include":
		t.include(f, r)
	}
}

func (t *tracer) local(f *file, path hclexpr.Path) {
	names := path.Names(1)
	if names == nil || f.locals[names[0]] == nil {
		t.open("local%s in %s", path, f.path)
		return
	}
	t.expression(f, f.locals[names[0]], path[1:])
}

func (t *tracer) dependency(f *file, r hclexpr.Ref) {
	names := r.Path.Names(1)
	if names == nil {
		t.open("%s in %s", r, f.path)
		return
	}
	if len(r.Path) > 1 && r.Path[1].Name != "outputs" {
		return // dependency.vpc.inputs: values that the other unit is given
	}
	if output := r.Path.Names(3); output != nil {
		t.fed.Outputs = append(t.fed.Outputs, Output{
			Dependency: names[0], Name: output[2], Path: slices.Clone(r.Path[3:]), Assumed: r.Written < 3,
			File: f.path, Line: f.line(names[0], output[2], r.Written),
		})
		return
	}
	if !slices.Contains(t.fed.Unnamed, names[0]) {
		t.fed.Unnamed = append(t.fed.Unnamed, names[0])
	}
}

// include follows include.root.inputs.x, and include.inputs.x for an include
// without a label.
func (t *tracer) include(f *file, r hclexpr.Ref) {
	for _, in := range t.config.included {
		path := r.Path
		if in.label != "" {
			if len(path) == 0 || path[0].Name != in.label {
				continue
			}
			path = path[1:]
		}
		names := path.Names(1)
		if names == nil {
			break
		}
		switch names[0] {
		case "inputs":
			if in.badInput != nil {
				break
			}
			t.expression(in, in.inputs, path[1:])
			return
		case "locals":
			t.local(in, path[1:])
			return
		case "dependency":
			// The names are those of this file: the blocks are merged into one list.
			t.dependency(f, hclexpr.Ref{Root: "dependency", Path: path[1:], Written: r.Written - (len(r.Path) - len(path[1:]))})
			return
		}
	}
	t.open("%s in %s", r, f.path)
}

// line finds the line with a reference to an output. The parser does not say
// where things are, so this searches the text, for people to have a look.
func (f *file) line(dependency, output string, written int) int {
	want := "dependency." + dependency + ".outputs"
	others := []string{want + `["` + output + `"]`}
	if written >= 3 {
		want += "." + output
	}
	for i, line := range strings.Split(f.text, "\n") {
		code := strings.TrimSpace(line)
		if strings.HasPrefix(code, "#") || strings.HasPrefix(code, "//") {
			continue
		}
		for _, w := range append(others, want) {
			_, rest, ok := strings.Cut(line, w)
			if !ok || startsWithName(rest) || written < 3 && rest != "" && strings.ContainsAny(rest[:1], ".[") {
				continue
			}
			return i + 1
		}
	}
	return 0
}

func startsWithName(s string) bool {
	return s != "" && (s[0] == '_' || s[0] == '-' || s[0] >= '0' && s[0] <= '9' || s[0]|0x20 >= 'a' && s[0]|0x20 <= 'z')
}
