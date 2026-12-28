package source

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// terraformModules is _load_terraform_modules_json: the folders of the modules
// that terraform init has downloaded, by their key in modules.json. dir is a
// source or a folder with the layout of a TF_DATA_DIR.
//
// The first file that exists counts: that of our own terraform init, that of
// the user's, or one in dir itself.
func (r *reader) terraformModules(dir string) map[string]string {
	type candidate struct {
		path    string
		dataDir bool
	}
	candidates := []candidate{
		{joinPath(dir, ".terraform/modules/modules.json"), false},
		{joinPath(dir, "modules/modules.json"), true},
	}
	if r.opt.DataDir != "" {
		own := joinPath(joinPath(dir, r.opt.DataDir), "modules/modules.json")
		candidates = append([]candidate{{own, true}}, candidates...)
	}
	for _, c := range candidates {
		data, err := os.ReadFile(r.path(c.path))
		if os.IsNotExist(err) {
			continue
		}
		var list struct {
			Modules []struct{ Key, Dir string }
		}
		if err == nil {
			err = json.Unmarshal(data, &list)
		}
		if err != nil {
			r.warn("cannot use %s: %v", c.path, err)
			return nil
		}
		modules := map[string]string{}
		for _, m := range list.Modules {
			if m.Key == "" || m.Dir == "" {
				continue // the root module has no key
			}
			if m.Dir = graph.SlashPath(m.Dir); !strings.HasPrefix(m.Dir, "/") && !graph.IsWindowsPath(m.Dir) {
				if c.dataDir {
					m.Dir = strings.TrimPrefix(m.Dir, ".terraform/")
				}
				m.Dir = graph.NormPath(joinPath(dir, m.Dir))
			}
			modules[m.Key] = m.Dir
		}
		return modules
	}
	return nil
}
