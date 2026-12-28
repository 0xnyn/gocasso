package units

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Unit is one unit found in a folder.
type Unit struct {
	Dir    string // absolute
	Config *Config
	// Err is set if the configuration cannot be read; Config is nil then.
	Err error
}

// Discover finds the units in a folder, by path, without running Terragrunt. A
// file that others include is not a unit, and neither is one that names no
// Terraform code: no source and no .tf file beside it.
func Discover(root string) ([]Unit, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var dirs []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error { //nolint:gosec // the folder that the user names
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == ".terragrunt-cache" || entry.Name() == ".terraform" || entry.Name() == ".git") {
			return fs.SkipDir
		}
		if !entry.IsDir() && entry.Name() == ConfigName {
			dirs = append(dirs, filepath.Dir(path))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return readAll(dirs), nil
}

func readAll(dirs []string) []Unit {
	var found []Unit
	parents := map[string]bool{}
	for _, dir := range dirs {
		c, err := Read(dir)
		found = append(found, Unit{dir, c, err})
		if err != nil {
			continue
		}
		for _, in := range c.Includes {
			parents[in.File] = true
		}
	}
	found = slices.DeleteFunc(found, func(u Unit) bool {
		return parents[filepath.Join(u.Dir, ConfigName)] || u.Err == nil && !u.Config.HasSource && !HasTerraform(u.Dir)
	})
	slices.SortFunc(found, func(a, b Unit) int { return strings.Compare(a.Dir, b.Dir) })
	return found
}

// HasTerraform reports whether a folder has .tf or .tofu files.
func HasTerraform(dir string) bool {
	for _, pattern := range []string{"*.tf", "*.tofu", "*.tf.json"} {
		entries, err := fs.Glob(os.DirFS(dir), pattern)
		if err == nil && len(entries) > 0 {
			return true
		}
	}
	return false
}
