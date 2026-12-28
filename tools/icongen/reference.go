package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// syncReference makes assets/icons the needed images of a TerraVision checkout,
// byte for byte, and records where they are from.
func syncReference(root, checkout string, t *tables) error {
	commit, err := referenceCommit(root, checkout)
	if err != nil {
		return err
	}
	ref := os.DirFS(checkout)
	record := referenceRecord{Commit: commit, SHA256: map[string]string{}}
	if record.Renderer, err = findRendererImages(ref); err != nil {
		return err
	}
	if err := checkPackURLs(ref); err != nil {
		return err
	}
	needed, err := t.needed(record.Renderer)
	if err != nil {
		return err
	}
	if err := record.audit(ref, needed); err != nil {
		return err
	}

	var missing []string
	for image := range needed {
		data, err := fs.ReadFile(ref, referenceRoot+image)
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, image)
			continue
		}
		if err != nil {
			return err
		}
		record.SHA256[image] = hash(data)
		if err := writeIfChanged(root, iconsDir+"/"+image, data); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("needed images that do not exist: %s", strings.Join(missing, ", "))
	}
	have, err := assetFiles(root)
	if err != nil {
		return err
	}
	for _, image := range have {
		if needed[image] == nil {
			if err := os.Remove(filepath.Join(root, iconsDir, image)); err != nil {
				return err
			}
		}
	}

	src, err := readSources(root)
	if errors.Is(err, fs.ErrNotExist) {
		src, err = &sources{}, nil
	}
	if err != nil {
		return err
	}
	src.Reference = record
	return src.write(root)
}

// referenceCommit returns the commit of a clean checkout. It must be the one
// that the icon and rule tables were made from.
func referenceCommit(root, checkout string) (string, error) {
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", checkout}, args...)...) //nolint:gosec // G204: the directory is the maintainer's own argument
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	commit, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %w", err)
	}
	changes, err := git("status", "--porcelain", "--", "resource_images", "resource_classes", "modules")
	if err != nil {
		return "", fmt.Errorf("git status: %w", err)
	}
	if changes != "" {
		return "", fmt.Errorf("the checkout has local changes:\n%s", changes)
	}
	var tables struct {
		Reference struct {
			Commit string `json:"commit"`
		} `json:"reference"`
	}
	const manifest = "testdata/rules/reference/manifest.json"
	data, err := fs.ReadFile(os.DirFS(root), manifest)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(data, &tables); err != nil {
		return "", fmt.Errorf("%s: %w", manifest, err)
	}
	if tables.Reference.Commit != commit {
		return "", fmt.Errorf("the checkout is at %s, but the tables were made from %s", commit, tables.Reference.Commit)
	}
	return commit, nil
}

// findRendererImages finds the images that the reference's drawing code loads by
// name. Each is read from the code, so that a change there is noticed.
func findRendererImages(ref fs.FS) ([]rendererImage, error) {
	const joined = `/ "resource_images"\s+/ "([^"]+)"\s+/ "([^"]+)"`
	var out []rendererImage
	for _, want := range []struct{ role, file, pattern string }{
		// _node_class_for returns Blank for a type without an icon
		{"blank", "resource_classes/generic/blank.py", `_icon_dir = "resource_images/([^"]+)"(?s:.*)class Blank\(_Blank\):\s+_icon = "([^"]+)"`},
		// Node._load_icon ends with this for Google Cloud
		{"gcp-generic", "resource_classes/__init__.py", `"resource_images/(generic)/(generic\.png)"`},
		{"footer-logo", "modules/drawing.py", `_FOOTER_LOGO = \(\s+Path\(__file__\)\.resolve\(\)\.parents\[1\]\s+` + joined},
		{"html-favicon", "modules/html_renderer.py", joined},
	} {
		source, err := fs.ReadFile(ref, want.file)
		if err != nil {
			return nil, err
		}
		found := regexp.MustCompile(want.pattern).FindAllSubmatchIndex(source, -1)
		if len(found) != 1 {
			return nil, fmt.Errorf("%s names the %s image %d times, not once; adapt findRendererImages", want.file, want.role, len(found))
		}
		at := found[0]
		out = append(out, rendererImage{
			Role:     want.role,
			Path:     path.Join(string(source[at[2]:at[3]]), string(source[at[4]:at[5]])),
			Evidence: fmt.Sprintf("%s:%d", want.file, 1+bytes.Count(source[:at[4]], []byte("\n"))),
		})
	}
	drawing, err := fs.ReadFile(ref, "modules/drawing.py")
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(drawing, []byte("\n    return Blank\n")) {
		return nil, errors.New("modules/drawing.py no longer falls back to Blank; adapt findRendererImages")
	}
	return out, nil
}

// audit counts the reference's images and compares them with what its code
// names and with what is needed.
func (r *referenceRecord) audit(ref fs.FS, needed map[string]*uses) error {
	r.Images = map[string]tally{}
	exists := map[string]bool{}
	err := fs.WalkDir(ref, "resource_images", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isImage(name) {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		image := strings.TrimPrefix(name, referenceRoot)
		exists[image] = true
		top, _, _ := strings.Cut(image, "/")
		t := r.Images[top]
		r.Images[top] = tally{t.Files + 1, t.Bytes + info.Size()}
		return nil
	})
	if err != nil {
		return err
	}

	byName, byClass, err := namedImages(ref)
	if err != nil {
		return err
	}
	r.Missing, r.NeverDrawn = []string{}, []string{}
	for _, image := range slices.Concat(byName, byClass) {
		if !exists[image] {
			r.Missing = append(r.Missing, image)
		}
	}
	for _, image := range byName {
		if exists[image] && needed[image] == nil {
			r.NeverDrawn = append(r.NeverDrawn, image)
		}
	}
	slices.Sort(r.Missing)
	r.Missing = slices.Compact(r.Missing)
	return nil
}

// namedImages returns the images that the reference's Python code names: as a
// path, and through the _icon_dir and _icon of a class.
func namedImages(ref fs.FS) (byName, byClass []string, err error) {
	var (
		literal = regexp.MustCompile(`resource_images/([\w./-]+\.(?:png|svg))`)
		joined  = regexp.MustCompile(`"resource_images"\s*/ "([^"]+)"\s*/ "([^"]+\.(?:png|svg))"`)
		brand   = regexp.MustCompile(`\("(terravision-icon[^"]*)", "image/`) // mcp_server.py's _BRAND_DIR
		class   = regexp.MustCompile(`(?m)^class (\w+)\((\w+)\):`)
		iconDir = regexp.MustCompile(`(?m)^    _icon_dir = \(?\s*"resource_images/([^"]+)"`)
		icon    = regexp.MustCompile(`(?m)^    _icon = "([^"]+)"`)
	)
	first := func(re *regexp.Regexp, text []byte) string {
		if m := re.FindSubmatch(text); m != nil {
			return string(m[1])
		}
		return ""
	}
	for _, dir := range []string{"modules", "resource_classes"} {
		dirs := map[string]string{} // package directory + class -> _icon_dir
		// WalkDir visits __init__.py, with the base classes, before other files
		err := fs.WalkDir(ref, dir, func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || path.Ext(name) != ".py" {
				return err
			}
			source, err := fs.ReadFile(ref, name)
			if err != nil {
				return err
			}
			for _, m := range literal.FindAllSubmatch(source, -1) {
				byName = append(byName, string(m[1]))
			}
			for _, m := range joined.FindAllSubmatch(source, -1) {
				byName = append(byName, path.Join(string(m[1]), string(m[2])))
			}
			for _, m := range brand.FindAllSubmatch(source, -1) {
				byName = append(byName, path.Join("terravision", string(m[1])))
			}
			classes := class.FindAllSubmatchIndex(source, -1)
			for i, at := range classes {
				end := len(source)
				if i+1 < len(classes) {
					end = classes[i+1][0]
				}
				body := source[at[1]:end]
				folder := path.Dir(name) + ":"
				own := first(iconDir, body)
				if own == "" {
					own = dirs[folder+string(source[at[4]:at[5]])]
				}
				dirs[folder+string(source[at[2]:at[3]])] = own
				if file := first(icon, body); file != "" {
					byClass = append(byClass, path.Join(own, file))
				}
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	slices.Sort(byName)
	slices.Sort(byClass)
	return slices.Compact(byName), slices.Compact(byClass), nil
}

func isImage(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".png" || ext == ".svg"
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
