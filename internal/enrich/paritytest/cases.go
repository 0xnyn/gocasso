package paritytest

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

// LastStep is the number of the last enrichment step. The oracle also has a
// state LastStep+1, after the final sort.
const LastStep = 18

// Case is one golden case. It is safe for concurrent use.
type Case struct {
	Name     string // "aws/bastion"
	Provider string // "aws"

	files fs.FS
	load  func() ([]snapshot, error)
}

// snapshot is a full recorded state. Its values are shared with the snapshots
// before and after and must not be changed.
type snapshot struct {
	step    string
	changed map[string]bool // the keys this step changed
	state   *graph.Dict
}

// Cases returns all golden cases, sorted by name. It finds testdata/golden from
// the working directory, which for a test is that of its package.
func Cases() ([]*Case, error) {
	root, err := findGolden()
	if err != nil {
		return nil, err
	}
	golden := os.DirFS(root)
	dirs, err := fs.Glob(golden, "*/*/steps")
	if err != nil {
		return nil, err
	}
	var cases []*Case
	for _, dir := range dirs {
		name := path.Dir(dir)
		files, err := fs.Sub(golden, name)
		if err != nil {
			return nil, err
		}
		c := &Case{Name: name, Provider: path.Dir(name), files: files}
		c.load = sync.OnceValues(c.readSnapshots)
		cases = append(cases, c)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("no golden cases in %s", root)
	}
	return cases, nil
}

func findGolden() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		golden := filepath.Join(dir, "testdata", "golden")
		if info, err := os.Stat(golden); err == nil && info.IsDir() {
			return golden, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("testdata/golden not found in the working directory or above it")
		}
		dir = parent
	}
}

func (c *Case) decode(name string) (*graph.Dict, error) {
	data, err := fs.ReadFile(c.files, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.Name, err)
	}
	v, err := graph.DecodeDump(data)
	if err != nil {
		return nil, fmt.Errorf("%s/%s: %w", c.Name, name, err)
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		return nil, fmt.Errorf("%s/%s: not an object", c.Name, name)
	}
	return d, nil
}

// readSnapshots overlays the step files on the input: each holds the keys that
// its step changed, and the names of those it removed.
func (c *Case) readSnapshots() ([]snapshot, error) {
	current, err := c.decode("input.tfdata.json")
	if err != nil {
		return nil, err
	}
	steps := []string{"loaded"}
	for _, s := range pipeline.Steps() {
		steps = append(steps, s.Name)
	}
	steps = append(steps, "sort_graphdict")
	snapshots := make([]snapshot, 0, len(steps))
	for i, step := range steps {
		delta, err := c.decode(fmt.Sprintf("steps/%02d-%s.json", i, step))
		if err != nil {
			return nil, err
		}
		next := &graph.Dict{}
		for key, v := range current.All() {
			next.Set(key, v)
		}
		s := snapshot{step: step, changed: map[string]bool{}, state: next}
		for key, v := range delta.GetDict("state").All() {
			next.Set(key, v)
		}
		for _, key := range delta.GetList("changed").Items {
			name, _ := key.(graph.Str)
			if !next.Has(string(name)) {
				return nil, fmt.Errorf("%s: step %s changed %q but does not hold it", c.Name, step, name)
			}
			s.changed[string(name)] = true
		}
		for _, key := range delta.GetList("removed").Items {
			name, _ := key.(graph.Str)
			next.Delete(string(name))
			s.changed[string(name)] = true
		}
		snapshots = append(snapshots, s)
		current = next
	}
	return snapshots, nil
}

func (c *Case) snapshot(step int) (snapshot, error) {
	snapshots, err := c.load()
	if err != nil {
		return snapshot{}, err
	}
	if step < 0 || step >= len(snapshots) {
		return snapshot{}, fmt.Errorf("no state after step %d; steps are 0 to %d", step, len(snapshots)-1)
	}
	return snapshots[step], nil
}

// State returns the oracle's state after a step: 0 is the loaded input, 1 to
// [LastStep] are the steps, LastStep+1 is after the final sort. The caller owns
// it.
//
// What the dumps cannot show is which values were one object in Python's
// memory. In the state returned here nothing is shared.
func (c *Case) State(step int) (*enrich.State, error) {
	s, err := c.snapshot(step)
	if err != nil {
		return nil, err
	}
	st, err := enrich.FromDict(s.state.DeepCopy())
	if err != nil {
		return nil, fmt.Errorf("%s after step %d: %w", c.Name, step, err)
	}
	return st, nil
}

// Input returns the state that a replay of the case starts with, made as the
// product makes it: like State(0), but with the sharing that the reference's
// loader leaves behind. With recaptured it has the base graph that the
// reference builds today, for the cases that [Case.Stale] names.
func (c *Case) Input(recaptured bool) (*enrich.State, error) {
	dump, err := c.Dump()
	if err != nil {
		return nil, err
	}
	if recaptured {
		base, err := c.decode("base.recaptured.json")
		if err != nil {
			return nil, err
		}
		dump.Set("original_graphdict", base.Get("graphdict"))
		dump.Set("original_metadata", base.Get("meta_data"))
		dump.Set("node_list", base.Get("node_list"))
	}
	st, err := Load(dump)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.Name, err)
	}
	return st, nil
}

// Dump returns input.tfdata.json, which the caller owns.
func (c *Case) Dump() (*graph.Dict, error) { return c.decode("input.tfdata.json") }

// File returns the content of one of the case's files.
func (c *Case) File(name string) ([]byte, error) { return fs.ReadFile(c.files, name) }

// Load makes the state that a replay of a dump starts with.
func Load(dump *graph.Dict) (*enrich.State, error) {
	st, err := enrich.FromReplay(dump)
	if err != nil {
		return nil, err
	}
	return st, st.DetectProvider()
}

// Stale reports whether the recorded base graph is not what the reference
// builds today, so that the case has a second pair of input and output.
func (c *Case) Stale() bool {
	_, err := fs.Stat(c.files, "base.recaptured.json")
	return err == nil
}

// CheckExport exports a state from after the last step, as graphdata does, and
// compares with the golden files. oracle-final.json must be equal byte for
// byte, expected.json in content, since it is formatted differently and its
// lists are not all sorted.
func (c *Case) CheckExport(st *enrich.State) (Diff, error) {
	return c.checkExport(st, "oracle-final.json", "expected.json")
}

// checkExport compares the export with the first file byte for byte and with
// all in content.
func (c *Case) checkExport(st *enrich.State, exact string, others ...string) (Diff, error) {
	st = st.Clone()
	pipeline.Finish(st)
	got := pipeline.Export(st)
	v, err := graph.DecodeJSON(got)
	if err != nil {
		return Diff{}, err
	}
	var d Diff
	for _, name := range append(others, exact) {
		want, err := c.decode(name)
		if err != nil {
			return Diff{}, err
		}
		d.graph(name, v, want)
	}
	want, err := fs.ReadFile(c.files, exact)
	if err != nil {
		return Diff{}, err
	}
	// The importer ends expected.recaptured.json with a newline.
	if text := strings.TrimSuffix(string(want), "\n"); d.Equal() && string(got) != text {
		d.Content = append(d.Content, exact+": same graph, but other bytes"+firstDifference(string(got), text))
	}
	return d, nil
}

func firstDifference(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			return fmt.Sprintf(", first in line %d: got %q, want %q", i+1, g[i], w[i])
		}
	}
	return fmt.Sprintf(": %d lines, want %d", len(g), len(w))
}
