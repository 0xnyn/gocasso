// Package skill embeds the agent skill in gocasso-cloud-diagrams: instructions,
// reference pages and example graphs for AI assistants. The MCP server serves
// them through diagram_guide, and tools/manifestgen packs the same files for
// assistants that read skills.
//
// The example graphs are kept in testdata, where the tests use them too, and
// appear here under examples/. Those that validate has something to say about are
// here in a corrected form, which wins: an example must not teach a mistake.
//
// Allowed imports from this module: testdata.
package skill

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/testdata"
)

// Name is the name of the skill and of its folder.
const Name = "gocasso-cloud-diagrams"

//go:embed gocasso-cloud-diagrams
var own embed.FS

// VersionPlaceholder stands for the version in SKILL.md. Published copies have
// the real one.
const VersionPlaceholder = "0.0.0-dev"

// shared maps folders of the skill to where their files are in testdata.
func shared() map[string]string {
	return map[string]string{
		"examples/gallery":  "graphs/gallery",
		"examples/patterns": "graphs/patterns",
	}
}

const annotationsSuffix = ".annotations.yml"

// Read returns a file of the skill. The name is relative to the skill's folder,
// with forward slashes.
func Read(name string) ([]byte, error) {
	data, err := own.ReadFile(path.Join(Name, name))
	if err == nil {
		return data, nil
	}
	dir, file := path.Split(path.Clean(name))
	folder, ok := shared()[path.Clean(dir)]
	if !ok {
		return nil, fmt.Errorf("the skill has no file %s", name)
	}
	if strings.HasSuffix(file, annotationsSuffix) {
		folder = "render/annotations"
	}
	data, err = testdata.Examples().ReadFile(path.Join(folder, file))
	if err != nil {
		return nil, fmt.Errorf("the skill has no file %s", name)
	}
	if strings.HasSuffix(file, annotationsSuffix) {
		// A comment at the top says how to draw it.
		data = []byte(strings.Replace(string(data), "terravision draw", "gocasso draw", 1))
	}
	return data, nil
}

// Files returns the names of all files of the skill, sorted.
func Files() ([]string, error) {
	var names []string
	err := fs.WalkDir(own, Name, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, strings.TrimPrefix(p, Name+"/"))
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list the skill: %w", err)
	}
	for to, from := range shared() {
		entries, err := testdata.Examples().ReadDir(from)
		if err != nil {
			return nil, fmt.Errorf("list the skill: %w", err)
		}
		for _, e := range entries {
			names = append(names, path.Join(to, e.Name()))
		}
	}
	annotations, err := testdata.Examples().ReadDir("render/annotations")
	if err != nil {
		return nil, fmt.Errorf("list the skill: %w", err)
	}
	for _, e := range annotations {
		names = append(names, path.Join("examples/gallery", e.Name()))
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}
