// Command manifestgen writes the files with which assistants find and start
// gocasso, all from integrations/template.json, so that names, descriptions and
// versions agree everywhere. See integrations/README.md.
//
// Without -version it refreshes the committed files, and the version of gocasso
// that the recipes, their examples and the pre-commit hooks install. With it, it makes what a
// release publishes: the plugins, the skill, the bundle for Claude Desktop and
// the entry for the MCP Registry. It publishes nothing itself.
package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/assets/skill"
)

//go:generate go run . -root ../..

func main() {
	var o options
	flag.StringVar(&o.root, "root", ".", "root `folder` of the repository")
	flag.StringVar(&o.version, "version", "", "`version` of a release, without v; needs -out")
	flag.StringVar(&o.out, "out", "", "write the files of a release to this `folder`")
	flag.StringVar(&o.date, "date", "", "RFC 3339 `time` for the files in archives, so that they are reproducible")
	flag.StringVar(&o.macos, "macos", "", "universal macOS `program` for the bundle")
	flag.StringVar(&o.windows, "windows", "", "Windows x64 `program` for the bundle")
	flag.Parse()
	if err := o.run(); err != nil {
		fmt.Fprintln(os.Stderr, "manifestgen:", err)
		os.Exit(1)
	}
}

type options struct {
	root, version, out, date, macos, windows string
}

// template is integrations/template.json.
type template struct {
	Name            string   `json:"name"`
	Title           string   `json:"title"`
	Summary         string   `json:"summary"` // at most 100 characters
	Description     string   `json:"description"`
	LongDescription string   `json:"long_description"`
	Author          author   `json:"author"`
	Repository      string   `json:"repository"`
	License         string   `json:"license"`
	Keywords        []string `json:"keywords"`
	Category        string   `json:"category"`
	RegistryName    string   `json:"registry_name"`
	Skill           string   `json:"skill"`
	Command         string   `json:"command"`
	Args            []string `json:"args"`
	OutputDir       struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"output_dir"`
	Tools []tool `json:"tools"`
}

type author struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func readTemplate(root string) (template, error) {
	var t template
	data, err := os.ReadFile(filepath.Join(root, "integrations", "template.json")) //nolint:gosec // a development program
	if err != nil {
		return t, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		return t, fmt.Errorf("template.json: %w", err)
	}
	if len(t.Summary) > 100 {
		return t, errors.New("template.json: the registry takes a summary of at most 100 characters")
	}
	return t, nil
}

// object keeps the order of its keys in JSON.
type object []member

type member struct {
	key   string
	value any
}

func (o object) MarshalJSON() ([]byte, error) {
	b := []byte{'{'}
	for i, m := range o {
		if i > 0 {
			b = append(b, ',')
		}
		key, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(m.value)
		if err != nil {
			return nil, err
		}
		b = append(append(append(b, key...), ':'), value...)
	}
	return append(b, '}'), nil
}

// iconFile is the project's icon, a square PNG of 512 pixels made from
// media/gocasso.png. It is below integrations.
const iconFile = "plugins/assets/icon.png"

// noChecksum stands for that of the bundle in the committed server.json.
const noChecksum = "0000000000000000000000000000000000000000000000000000000000000000"

// manifests returns the generated files by their path below integrations.
func manifests(t template, version, bundleSum string) (map[string][]byte, error) {
	servers := object{{t.Name, object{{"command", t.Command}, {"args", t.Args}}}}
	about := object{
		{"name", t.Skill},
		{"description", t.Description},
		{"version", version},
		{"author", t.Author},
		{"homepage", t.Repository},
		{"repository", t.Repository},
		{"license", t.License},
		{"keywords", t.Keywords},
	}
	parts := object{{"skills", []string{"./skills/" + t.Skill}}, {"mcpServers", servers}}
	program := "${__dirname}/server/" + t.Command
	files := map[string]any{
		// Only plugin.json may have the icon: Claude Code warns about it in a
		// marketplace entry.
		"plugins/.claude-plugin/plugin.json": slices.Concat(about, object{{"icon", "./assets/icon.png"}}, parts),
		"plugins/.claude-plugin/marketplace.json": object{
			{"name", t.Name},
			{"owner", t.Author},
			{"metadata", object{{"description", t.Summary}, {"version", version}}},
			{"plugins", []object{slices.Concat(object{{"source", "./"}, {"category", t.Category}}, about, parts)}},
		},
		// Codex prefers its own file, and shows the website from it; Claude Code
		// refuses that key.
		"plugins/.codex-plugin/plugin.json": slices.Concat(about, object{{"interface", object{
			{"websiteURL", t.Repository}, {"logo", "./assets/icon.png"}, {"composerIcon", "./assets/icon.png"},
		}}}, parts),
		"plugins/gemini-extension.json": object{
			{"name", t.Name},
			{"version", version},
			{"description", t.Description},
			{"contextFileName", "gemini-extension.md"},
			{"mcpServers", servers},
		},
		"mcpb/manifest.json": object{
			{"manifest_version", "0.4"},
			{"name", t.Name},
			{"display_name", t.Title},
			{"version", version},
			{"description", t.Description},
			{"long_description", t.LongDescription},
			{"author", t.Author},
			{"repository", object{{"type", "git"}, {"url", t.Repository}}},
			{"homepage", t.Repository},
			{"support", t.Repository + "/issues"},
			{"icon", "icon.png"},
			{"license", t.License},
			{"keywords", t.Keywords},
			{"server", object{
				{"type", "binary"},
				{"entry_point", "server/" + t.Command},
				{"mcp_config", object{
					{"command", program},
					{"args", []string{"mcp", "--output-dir", "${user_config.output_dir}"}},
					{"platform_overrides", object{{"win32", object{{"command", program + ".exe"}}}}},
				}},
			}},
			{"user_config", object{{"output_dir", object{
				{"type", "directory"},
				{"title", t.OutputDir.Title},
				{"description", t.OutputDir.Description},
				{"required", false},
				{"default", "${DOCUMENTS}/" + t.Name},
			}}}},
			{"tools", t.Tools},
			{"compatibility", object{{"platforms", []string{"darwin", "win32"}}}},
		},
		"mcpb/server.json": object{
			{"$schema", "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json"},
			{"name", t.RegistryName},
			{"title", t.Title},
			{"description", t.Summary},
			{"repository", object{{"url", t.Repository}, {"source", "github"}}},
			{"version", version},
			{"packages", []object{{
				{"registryType", "mcpb"},
				{"identifier", fmt.Sprintf("%s/releases/download/v%s/%s.mcpb", t.Repository, version, t.Name)},
				{"fileSha256", bundleSum},
				{"transport", object{{"type", "stdio"}}},
			}}},
		},
	}
	out := map[string][]byte{}
	for name, v := range files {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		if err := e.Encode(v); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = b.Bytes()
	}
	return out, nil
}

func (o options) run() error {
	t, err := readTemplate(o.root)
	if err != nil {
		return err
	}
	if o.version == "" {
		files, err := manifests(t, skill.VersionPlaceholder, noChecksum)
		if err != nil {
			return err
		}
		if err := writeAll(filepath.Join(o.root, "integrations"), files); err != nil {
			return err
		}
		version, err := pinned(o.root)
		if err != nil {
			return err
		}
		if files, err = withPins(o.root, version); err != nil {
			return err
		}
		return writeAll(o.root, files)
	}
	return o.release(t)
}

var semantic = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

func (o options) release(t template) error {
	if !semantic.MatchString(o.version) || o.out == "" || o.macos == "" || o.windows == "" {
		return errors.New("a release needs -out, -macos, -windows and a -version such as 1.2.3")
	}
	modified, err := time.Parse(time.RFC3339, o.date)
	if err != nil {
		return fmt.Errorf("-date: %w", err)
	}
	files, err := manifests(t, o.version, noChecksum)
	if err != nil {
		return err
	}
	bundle := map[string][]byte{"manifest.json": files["mcpb/manifest.json"]}
	for name, source := range map[string]string{
		"server/" + t.Command: o.macos, "server/" + t.Command + ".exe": o.windows,
		"LICENSE":                filepath.Join(o.root, "LICENSE"),
		"NOTICE":                 filepath.Join(o.root, "NOTICE"),
		"CREDITS.md":             filepath.Join(o.root, "CREDITS.md"),
		"THIRD_PARTY_NOTICES.md": filepath.Join(o.root, "THIRD_PARTY_NOTICES.md"),
		"icon.png":               filepath.Join(o.root, "integrations", filepath.FromSlash(iconFile)),
	} {
		if bundle[name], err = os.ReadFile(filepath.Clean(source)); err != nil {
			return err
		}
	}
	packed, err := pack(bundle, modified)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(packed)
	if files, err = manifests(t, o.version, hex.EncodeToString(sum[:])); err != nil {
		return err
	}
	instructions, err := os.ReadFile(filepath.Join(o.root, "integrations", "plugins", "gemini-extension.md"))
	if err != nil {
		return err
	}
	skillFiles, err := readSkill(o.version)
	if err != nil {
		return err
	}
	skillZip, err := pack(skillFiles, modified)
	if err != nil {
		return err
	}
	out := map[string][]byte{
		t.Name + ".mcpb": packed, t.Skill + ".zip": skillZip, "server.json": files["mcpb/server.json"],
		"plugins/gemini-extension.md": instructions,
		iconFile:                      bundle["icon.png"],
	}
	for name, data := range files {
		if strings.HasPrefix(name, "plugins/") {
			out[name] = data
		}
	}
	for name, data := range skillFiles {
		out["plugins/skills/"+name] = data
	}
	return writeAll(o.out, out)
}

// readSkill returns the files of the skill, in its folder, with the version.
func readSkill(version string) (map[string][]byte, error) {
	names, err := skill.Files()
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, name := range names {
		data, err := skill.Read(name)
		if err != nil {
			return nil, err
		}
		if name == "SKILL.md" {
			data = bytes.Replace(data, []byte(skill.VersionPlaceholder), []byte(version), 1)
		}
		out[path.Join(skill.Name, name)] = data
	}
	return out, nil
}

// pack makes a zip archive that is the same for the same input. Programs, which
// are in server/, can be executed.
func pack(files map[string][]byte, modified time.Time) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	names := slices.SortedFunc(maps.Keys(files), func(a, b string) int {
		// The manifest comes first, for those who only look at that.
		return cmp.Or(cmp.Compare(strings.Count(a, "/"), strings.Count(b, "/")), cmp.Compare(a, b))
	})
	for _, name := range names {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified.UTC()}
		h.SetMode(0o644)
		if strings.HasPrefix(name, "server/") {
			h.SetMode(0o755)
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeAll(dir string, files map[string][]byte) error {
	for name, data := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // for publishing
			return err
		}
		if err := os.WriteFile(file, data, 0o644); err != nil { //nolint:gosec // for publishing
			return err
		}
	}
	return nil
}
