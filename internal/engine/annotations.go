package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
)

// ErrNotYAML means that an annotation file was read, but cannot be understood.
var ErrNotYAML = errors.New("not a YAML file")

// notYAML keeps the text of the error that it marks.
type notYAML struct{ error }

func (e notYAML) Is(target error) bool { return target == ErrNotYAML }
func (e notYAML) Unwrap() error        { return e.error }

// AnnotationReport is the result of checking an annotation file.
type AnnotationReport struct {
	// Errors are mistakes in the file itself.
	Errors []string
	// Warnings say what would have no effect.
	Warnings []string
	// Sections are the keys of the file, in its order.
	Sections []string
}

// OK reports whether the file can be used.
func (r AnnotationReport) OK() bool { return len(r.Errors) == 0 }

// Text returns the report as lines, in the form of validate.Report.
func (r AnnotationReport) Text() string {
	var b strings.Builder
	for _, e := range r.Errors {
		b.WriteString(e + "\n")
	}
	for _, w := range r.Warnings {
		b.WriteString("WARNING: " + w + "\n")
	}
	if r.OK() {
		b.WriteString("OK: " + strings.Join(r.Sections, ", ") + "\n")
	}
	return b.String()
}

// CheckAnnotations checks an annotation file (YAML). With graphFile, it is also
// checked against that graph, for which fewer sections are allowed. An error
// means that a file could not be read.
func CheckAnnotations(path, graphFile string) (AnnotationReport, error) {
	var r AnnotationReport
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return r, fmt.Errorf("read annotations: %w", err)
	}
	v, err := annot.DecodeYAML(data)
	if err != nil {
		var y *annot.YAMLError
		if errors.As(err, &y) {
			err = errors.New(y.Text(path))
		}
		return r, notYAML{fmt.Errorf("%s: %w", path, err)}
	}
	d, ok := v.(*graph.Dict)
	if !ok || d.Len() == 0 {
		r.Errors = append(r.Errors, "An annotation file must be a YAML mapping with sections such as title and connect.")
		return r, nil
	}
	r.Sections = d.Keys()
	for key, value := range d.All() {
		r.section(key, value)
	}
	r.patterns(d)
	if !d.Has("format") {
		r.Warnings = append(r.Warnings, "There is no format; write format: 0.3.")
	}
	if graphFile == "" || !r.OK() {
		return r, nil
	}
	if _, err := LoadGraph(graphFile, GraphOptions{}); err != nil {
		return r, err
	}
	if _, err := LoadGraph(graphFile, GraphOptions{
		Annotations: path, Warn: func(m string) { r.Warnings = append(r.Warnings, m) },
	}); err != nil {
		r.Errors = append(r.Errors, err.Error())
	}
	return r, nil
}

func (r *AnnotationReport) section(key string, v graph.Value) {
	fail := func(format string, args ...any) { r.Errors = append(r.Errors, fmt.Sprintf(format, args...)) }
	check := func(err error) {
		if err != nil {
			r.Errors = append(r.Errors, err.Error())
		}
	}
	switch key {
	case "format":
		if !slices.Contains(annot.SupportedFormats(), graph.PyStr(v)) {
			fail("format %s is not supported; there are %s.", graph.PyRepr(v), strings.Join(annot.SupportedFormats(), ", "))
		}
	case "title":
		if _, ok := v.(graph.Str); !ok {
			fail("title must be a text.")
		}
	case "fontsize", "iconsize":
		if n, ok := v.(graph.Int); !ok || n <= 0 {
			fail("%s must be a whole number of points.", key)
		}
	case "connect", "disconnect":
		r.links(key, v)
	case "add":
		d, ok := v.(*graph.Dict)
		if !ok {
			fail("add must map each new node to its attributes.")
			return
		}
		for node, attrs := range d.All() {
			if _, ok := attrs.(*graph.Dict); !ok && attrs != nil {
				fail("add: %s must have a mapping of attributes, or nothing.", node)
			}
		}
	case "remove":
		l, ok := v.(*graph.List)
		if !ok || slices.ContainsFunc(l.Items, func(item graph.Value) bool { _, isStr := item.(graph.Str); return !isStr }) {
			fail("remove must be a list of nodes.")
		}
	case "update":
		check(annot.CheckAttributeUpdates(v, "update"))
	case "flows":
		check(annot.CheckFlows(v))
	case "generated_by":
	default:
		fail("%s is not an annotation section. There are %s, add, remove, disconnect.", key, strings.Join(annot.GraphAnnotationKeys(), ", "))
	}
}

// links checks connect and disconnect.
func (r *AnnotationReport) links(section string, v graph.Value) {
	fail := func(format string, args ...any) { r.Errors = append(r.Errors, fmt.Sprintf(format, args...)) }
	d, ok := v.(*graph.Dict)
	if !ok {
		fail("%s must map each node to a list of nodes.", section)
		return
	}
	for node, targets := range d.All() {
		l, ok := targets.(*graph.List)
		if !ok {
			fail("%s: %s must have a list of nodes.", section, node)
			continue
		}
		labels := false
		for _, item := range l.Items {
			switch item := item.(type) {
			case graph.Str:
			case *graph.Dict:
				labels = true
				if item.Len() != 1 || section == "disconnect" {
					fail("%s: an entry of %s must be %s.", section, node,
						map[string]string{"connect": `a node, or one "node: label"`, "disconnect": "a node"}[section])
				}
			default:
				fail("%s: an entry of %s must be the name of a node.", section, node)
			}
		}
		if labels && strings.Contains(node, "*") {
			r.Warnings = append(r.Warnings, fmt.Sprintf("connect: labels are not drawn for the pattern %s; name each node.", node))
		}
	}
}

// patterns finds those that draw ignores because they match every node.
func (r *AnnotationReport) patterns(d *graph.Dict) {
	for _, section := range []string{"connect", "disconnect", "remove", "update"} {
		var names []string
		switch v := d.Get(section).(type) {
		case *graph.Dict:
			names = v.Keys()
		case *graph.List:
			for _, item := range v.Items {
				names = append(names, graph.PyStr(item))
			}
		}
		for _, name := range names {
			if section == "remove" && slices.Contains([]string{"aws_*", "azurerm_*", "google_*"}, name) {
				r.Warnings = append(r.Warnings, fmt.Sprintf("remove: the pattern %s matches every resource of the provider and is ignored if there are no others", name))
			}
			if strings.Contains(name, "*") && strings.Trim(name, "*.") == "" {
				r.Warnings = append(r.Warnings, fmt.Sprintf("%s: the pattern %s matches every node and is ignored; name a type, such as aws_sns_topic.*", section, name))
			}
		}
	}
}
