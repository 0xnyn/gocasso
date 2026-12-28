// Package enginetest gives tests everything there is to draw: the final states
// of all golden cases and all graph files under testdata/graphs, the gallery's
// with their annotations. It is not part of the product.
//
// Allowed imports from this module: engine, enrich, enrich/paritytest, graph.
package enginetest

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
)

// SimplifiedSuffix ends the name of a case that is drawn with --simplified.
const SimplifiedSuffix = "+simplified"

// Case is something to draw.
type Case struct {
	// Name is golden/<provider>/<case>, gallery/<graph> or patterns/<graph>.
	Name string
	// State returns a new state, ready to be drawn.
	State func() (*enrich.State, error)
}

// Root returns the root of the repository, found from the working directory.
func Root() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod above the working directory")
		}
		dir = parent
	}
}

// Cases returns all cases as gocasso draws them: the golden ones, which come
// first, with the default corrections. With simplified each comes twice.
func Cases(simplified bool) ([]Case, error) {
	return list(simplified, func(c *paritytest.Case) (*enrich.State, error) {
		st, err := c.Input(false)
		if err != nil {
			return nil, err
		}
		r, err := paritytest.RunCorrected(context.Background(), st, enrich.DefaultCorrections())
		return r.State, err
	})
}

// RecordedCases returns the same with the golden states that the reference
// recorded, mistakes included. They are those of [Reference].
func RecordedCases(simplified bool) ([]Case, error) {
	return list(simplified, func(c *paritytest.Case) (*enrich.State, error) { return c.State(paritytest.LastStep + 1) })
}

func list(simplified bool, final func(*paritytest.Case) (*enrich.State, error)) ([]Case, error) {
	golden, err := paritytest.Cases()
	if err != nil {
		return nil, err
	}
	var cases []Case
	for _, c := range golden {
		cases = append(cases, Case{Name: "golden/" + c.Name, State: func() (*enrich.State, error) { return final(c) }})
	}
	root, err := Root()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(root, "testdata", "graphs", "*", "*.tvg.json"))
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	for _, file := range files {
		folder := filepath.Base(filepath.Dir(file))
		name := strings.TrimSuffix(filepath.Base(file), ".tvg.json")
		var opt engine.GraphOptions
		if folder == "gallery" {
			opt.Annotations = filepath.Join(root, "testdata", "render", "annotations", name+".annotations.yml")
		}
		cases = append(cases, Case{Name: folder + "/" + name, State: func() (*enrich.State, error) {
			return engine.LoadGraph(file, opt)
		}})
	}
	if !simplified {
		return cases, nil
	}
	var all []Case
	for _, c := range cases {
		all = append(all, c, Case{Name: c.Name + SimplifiedSuffix, State: func() (*enrich.State, error) {
			st, err := c.State()
			if err != nil {
				return nil, err
			}
			return st, engine.Simplify(st)
		}})
	}
	return all, nil
}

// Drawing is what the reference draws for a case; see tools/gallery/reference.py.
type Drawing struct {
	Boxes []struct{ Name, Class, Parent string }
	Nodes []struct {
		Name, Parent, Steps, Colors string
		Edge, Badge                 bool
	}
	Arrows []struct {
		From, To, Dir, Style, Text, Steps, Colors, Kind, Count string
	}
	Hidden []string
	// Labels has, by node, the address range and the card and box labels of
	// each label mode. A value that is not a string says which exception the
	// reference raises.
	Labels map[string][7]any
	Legend []map[string]string
	Links  []string
}

// Reference returns the recorded drawings by case name.
func Reference() (map[string]Drawing, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(root, "testdata", "render", "reference.json.gz")) //nolint:gosec // a fixed path
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	var all struct{ Cases map[string]Drawing }
	if err := json.NewDecoder(z).Decode(&all); err != nil {
		return nil, fmt.Errorf("reference.json.gz: %w", err)
	}
	return all.Cases, nil
}
