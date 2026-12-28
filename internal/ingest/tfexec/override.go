package tfexec

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
)

// overrideBody replaces any backend by a local one with its state in stateDir.
// With both paths set, no state in the module's folder takes part.
//
// It also replaces a "cloud" block. The reference strips those from the source,
// saying that an override cannot disable them; with Terraform 1.4.7 and 1.17.3
// and OpenTofu 1.6.3 and 1.13.13 it does (project/spikes/S4-overlay-workdir.md).
func overrideBody(stateDir string) string {
	return "terraform {\n  backend \"local\" {\n" +
		"    path          = " + quoteHCL(filepath.ToSlash(filepath.Join(stateDir, "gocasso.tfstate"))) + "\n" +
		"    workspace_dir = " + quoteHCL(filepath.ToSlash(filepath.Join(stateDir, "workspaces"))) + "\n  }\n}\n"
}

func quoteHCL(s string) string {
	quoted, err := json.Marshal(s) // cannot fail for a string
	if err != nil {
		return `""`
	}
	return strings.NewReplacer("${", "$${", "%{", "%%{").Replace(string(quoted))
}

// overrideName returns a name for the override file that sorts after all others,
// since the last backend block wins.
//
// Differs from upstream, whose terravision_override.tf loses against a file such
// as zz_override.tf, so that init talks to the real backend.
func overrideName(entries []fs.DirEntry) string {
	name := "zz_gocasso_override.tf"
	last := ""
	for _, e := range entries {
		stem := strings.TrimSuffix(e.Name(), ".json")
		if isOverride(stem) && e.Name() > last {
			last = e.Name()
		}
	}
	if last >= name {
		stem, _, _ := strings.Cut(last, "override.t")
		name = strings.TrimSuffix(stem, "_") + "~gocasso_override.tf"
	}
	return name
}

func isOverride(name string) bool {
	return name == "override.tf" || name == "override.tofu" ||
		strings.HasSuffix(name, "_override.tf") || strings.HasSuffix(name, "_override.tofu")
}

var cloudBlock = regexp.MustCompile(`\bcloud\s*\{`)

// hasCloudBlock reports whether a module has a "cloud" block in a "terraform"
// block.
//
// Differs from upstream, whose _neutralize_cloud_blocks searches the text and so
// takes a comment or a string for one (KW-193). All that follows from it here is a
// message and the lack of -reconfigure.
func hasCloudBlock(dir string) bool {
	files, err := filepath.Glob(filepath.Join(escapeGlob(dir), "*.tf"))
	return err == nil && slices.ContainsFunc(files, func(file string) bool {
		data, err := os.ReadFile(file) //nolint:gosec // a file of the user's module
		if err != nil {
			return false
		}
		text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data))
		parsed, err := pyhcl2.Parse(text)
		if err != nil {
			return cloudBlock.MatchString(text) // then the text has to do
		}
		blocks := parsed.GetList("terraform")
		return blocks != nil && slices.ContainsFunc(blocks.Items, func(v graph.Value) bool {
			block, _ := v.(*graph.Dict)
			return block.Has("cloud")
		})
	})
}

func escapeGlob(dir string) string {
	if filepath.Separator == '\\' {
		return dir // there is no escape on Windows
	}
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(dir)
}
