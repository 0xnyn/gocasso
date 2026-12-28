package source

import (
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// This file has the corrections that [Exact] selects.

func (r *reader) corrected(entry int) {
	if !slices.Contains(r.result.Corrected, entry) {
		r.result.Corrected = append(r.result.Corrected, entry)
	}
}

func callPath(outer, call string) string {
	if outer == "" {
		return call
	}
	return outer + "." + call
}

// varFilesInOrder corrects KW-69. Terraform reads terraform.tfvars, then
// terraform.tfvars.json, then *.auto.tfvars by name, all in the folder of the
// root module, and then the files that the user names. Later ones win.
func (r *reader) varFilesInOrder(files []string, own map[string]bool) []string {
	var plain, auto []string
	for _, file := range files {
		name := path.Base(filepath.ToSlash(file))
		switch faithful := strings.Contains(file, "auto.tfvars") || strings.Contains(file, "terraform.tfvars"); {
		case name == "terraform.tfvars" && own[file]:
			plain = append(plain, file)
		case strings.HasSuffix(name, ".auto.tfvars") && own[file]:
			auto = append(auto, file)
		case faithful:
			r.corrected(69)
			continue
		default:
			continue
		}
		r.progress("  Will use auto variables from file : %s", file)
	}
	if len(r.opt.VarFiles) > 0 && len(plain)+len(auto) > 0 {
		r.corrected(69)
	}
	return slices.Concat(plain, auto, r.opt.VarFiles)
}

// isCode reports whether a file has code (KW-190).
func (r *reader) isCode(dir, name string) bool {
	switch {
	case strings.HasSuffix(name, ".tf"), strings.HasSuffix(name, ".tf.json"):
		// OpenTofu reads x.tofu in place of x.tf, and x.tofu.json of x.tf.json.
		if stem := strings.TrimSuffix(strings.TrimSuffix(name, ".json"), ".tf"); r.opt.Exact.Tofu &&
			r.isFile(joinPath(dir, stem+".tofu"+strings.TrimPrefix(name, stem+".tf"))) {
			r.corrected(190)
			return false
		}
		if strings.HasSuffix(name, ".json") {
			r.corrected(190)
		}
		return true
	case strings.HasSuffix(name, ".tofu"), strings.HasSuffix(name, ".tofu.json"):
		stem := strings.TrimSuffix(strings.TrimSuffix(name, ".json"), ".tofu")
		if !r.opt.Exact.Tofu && r.isFile(joinPath(dir, stem+".tf"+strings.TrimPrefix(name, stem+".tofu"))) {
			return false
		}
		r.corrected(190)
		return true
	}
	// Terraform does not know .TF, but the reference does.
	return strings.HasSuffix(strings.ToLower(name), ".tf")
}

func isOverride(file string) bool {
	stem, _, _ := strings.Cut(path.Base(filepath.ToSlash(file)), ".")
	return stem == "override" || strings.HasSuffix(stem, "_override")
}

// mergeOverrides puts what override files say into the blocks that they
// override, in the order of the names of the files, as Terraform does: an
// argument, or all nested blocks of a type, take the place of those there were.
func (r *reader) mergeOverrides() {
	for _, section := range sections() {
		byFile := r.result.TFData.GetDict("all_" + section)
		for _, file := range byFile.Keys() {
			if !isOverride(file) {
				continue
			}
			left := graph.NewList()
			list, _ := byFile.Get(file).(*graph.List)
			if list == nil {
				continue
			}
			for _, item := range list.Items {
				block, _ := item.(*graph.Dict)
				if !r.override(byFile, file, section, block) {
					left.Append(item)
				}
			}
			r.corrected(190)
			if len(left.Items) == 0 {
				byFile.Delete(file)
			} else {
				byFile.Set(file, left)
			}
		}
	}
}

// override merges a block into the one with its name in the same folder, and
// reports whether there is one.
func (r *reader) override(byFile *graph.Dict, file, section string, block *graph.Dict) bool {
	// The names of resources and data sources are below their type; locals have
	// no name.
	depth := map[string]int{"resource": 2, "data": 2, "locals": 0}
	levels, ok := depth[section]
	if !ok {
		levels = 1
	}
	var names []string
	body := block
	for range levels {
		if body.Len() == 0 {
			return false
		}
		name := body.Keys()[0]
		names, body = append(names, name), body.GetDict(name)
	}
	if body == nil {
		return false
	}
	done := false
	for other, v := range byFile.All() {
		if isOverride(other) || path.Dir(filepath.ToSlash(other)) != path.Dir(filepath.ToSlash(file)) {
			continue
		}
		list, _ := v.(*graph.List)
		if list == nil {
			continue
		}
		for _, item := range list.Items {
			target, _ := item.(*graph.Dict)
			for _, name := range names {
				target = target.GetDict(name)
			}
			if target == nil || section == "provider" && target.Get("alias") != body.Get("alias") {
				continue
			}
			for key, value := range body.All() {
				if section != "locals" || target.Has(key) {
					target.Set(key, value)
					done = true
				}
			}
		}
	}
	return done
}

// jsonBlocks reads a file in the JSON syntax into the shape of the parser for
// HCL: a list of blocks for each section, each under its type and name. Texts in
// it are templates, as in HCL.
func jsonBlocks(text string) (*graph.Dict, error) {
	v, err := graph.DecodeJSON([]byte(text))
	if err != nil {
		return nil, err
	}
	result := &graph.Dict{}
	add := func(section string, labels []string, body graph.Value) {
		for _, label := range slices.Backward(labels) {
			outer := &graph.Dict{}
			outer.Set(label, body)
			body = outer
		}
		list := result.GetList(section)
		if list == nil {
			list = graph.NewList()
			result.Set(section, list)
		}
		list.Append(body)
	}
	// each visits the objects that a value stands for: itself, or those in it.
	each := func(v graph.Value, visit func(*graph.Dict)) {
		if d, ok := v.(*graph.Dict); ok {
			visit(d)
		} else if l, ok := v.(*graph.List); ok {
			for _, item := range l.Items {
				if d, ok := item.(*graph.Dict); ok {
					visit(d)
				}
			}
		}
	}
	each(v, func(file *graph.Dict) {
		for section, blocks := range file.All() {
			each(blocks, func(named *graph.Dict) {
				if section == "locals" {
					add(section, nil, named)
					return
				}
				for name, inner := range named.All() {
					each(inner, func(body *graph.Dict) {
						if section != "resource" && section != "data" {
							add(section, []string{name}, body)
							return
						}
						for own, v := range body.All() {
							each(v, func(attributes *graph.Dict) { add(section, []string{name, own}, attributes) })
						}
					})
				}
			})
		}
	})
	return result, nil
}
