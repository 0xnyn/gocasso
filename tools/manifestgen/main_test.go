package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/assets/skill"
)

const root = "../.."

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCommittedFilesAreUpToDate(t *testing.T) {
	t.Parallel()
	tpl, err := readTemplate(root)
	must(t, err)
	files, err := manifests(tpl, skill.VersionPlaceholder, noChecksum)
	must(t, err)
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(root, "integrations", name)) //nolint:gosec // a test
		must(t, err)
		if !bytes.Equal(got, want) {
			t.Errorf("integrations/%s is out of date; run go generate ./tools/manifestgen", name)
		}
	}
	if tpl.Skill != skill.Name {
		t.Errorf("the template names the skill %s, its folder is %s", tpl.Skill, skill.Name)
	}
}

func readJSON(t *testing.T, file string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(file))
	must(t, err)
	var v map[string]any
	must(t, json.Unmarshal(data, &v))
	return v
}

// The bundle lists what the server offers, except the tool for the view.
func TestToolsOfTheBundle(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(root, "testdata", "mcp", "tools-list.json"))
	must(t, err)
	var served []struct{ Name string }
	must(t, json.Unmarshal(data, &served))
	want := []string{"diagram_file"}
	for _, tool := range readJSON(t, filepath.Join(root, "integrations", "mcpb", "manifest.json"))["tools"].([]any) {
		want = append(want, tool.(map[string]any)["name"].(string))
	}
	var got []string
	for _, tool := range served {
		got = append(got, tool.Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the server has %v, the bundle and the view %v", got, want)
	}
}

// Ports of test_plugin_manifests.py, on what a release makes.
func TestRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mac, win := filepath.Join(dir, "mac"), filepath.Join(dir, "win")
	must(t, os.WriteFile(mac, []byte("mac program"), 0o600))
	must(t, os.WriteFile(win, []byte("windows program"), 0o600))
	o := options{root: root, version: "9.8.7", date: "2026-01-02T03:04:05Z", macos: mac, windows: win, out: filepath.Join(dir, "a")}
	must(t, o.run())

	// Every place that states a version has this one.
	plugins := filepath.Join(o.out, "plugins")
	claude := readJSON(t, filepath.Join(plugins, ".claude-plugin", "plugin.json"))
	market := readJSON(t, filepath.Join(plugins, ".claude-plugin", "marketplace.json"))
	codex := readJSON(t, filepath.Join(plugins, ".codex-plugin", "plugin.json"))
	gemini := readJSON(t, filepath.Join(plugins, "gemini-extension.json"))
	registry := readJSON(t, filepath.Join(o.out, "server.json"))
	inMarket := market["plugins"].([]any)[0].(map[string]any)
	text, err := os.ReadFile(filepath.Join(plugins, "skills", skill.Name, "SKILL.md")) //nolint:gosec // a test
	must(t, err)
	m := regexp.MustCompile(`(?m)^  version: "([^"]+)"`).FindSubmatch(text)
	if m == nil {
		t.Fatal("SKILL.md has no version")
	}
	for name, got := range map[string]any{
		"plugin.json": claude["version"], "marketplace": market["metadata"].(map[string]any)["version"], "marketplace plugin": inMarket["version"],
		"codex": codex["version"], "gemini": gemini["version"], "registry": registry["version"], "skill": string(m[1]),
	} {
		if got != "9.8.7" {
			t.Errorf("%s has version %v", name, got)
		}
	}
	// test_codex_manifest_is_the_claude_one_plus_its_own_fields
	if website := codex["interface"].(map[string]any)["websiteURL"]; website != claude["homepage"] {
		t.Errorf("website = %v", website)
	}
	// Both, and the bundle below, have the icon.
	logo := codex["interface"].(map[string]any)["logo"].(string)
	if logo != claude["icon"] {
		t.Errorf("icons %v and %v", logo, claude["icon"])
	}
	if _, err := os.Stat(filepath.Join(plugins, logo)); err != nil {
		t.Error(err)
	}
	delete(codex, "interface")
	delete(claude, "icon")
	a, _ := json.Marshal(codex)
	b, _ := json.Marshal(claude)
	if !bytes.Equal(a, b) {
		t.Errorf("Codex and Claude differ:\n%s\n%s", a, b)
	}
	// The skill the plugins point at is there, with its examples.
	for _, file := range []string{"references/graph-format.md", "examples/gallery/aws-eks-karpenter.tvg.json", "examples/patterns/aws-eks.tvg.json"} {
		if _, err := os.Stat(filepath.Join(plugins, claude["skills"].([]any)[0].(string), file)); err != nil {
			t.Error(err)
		}
	}

	bundle, err := os.ReadFile(filepath.Join(o.out, "gocasso.mcpb"))
	must(t, err)
	sum := sha256.Sum256(bundle)
	pkg := registry["packages"].([]any)[0].(map[string]any)
	if pkg["fileSha256"] != hex.EncodeToString(sum[:]) {
		t.Error("the checksum in server.json is not that of the bundle")
	}
	if want := "https://github.com/0xnyn/gocasso/releases/download/v9.8.7/gocasso.mcpb"; pkg["identifier"] != want {
		t.Errorf("identifier = %v", pkg["identifier"])
	}
	z, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	must(t, err)
	if z.File[0].Name != "CREDITS.md" { // sorted by name
		t.Errorf("the first file is %s", z.File[0].Name)
	}
	inBundle := map[string]bool{}
	for _, f := range z.File {
		inBundle[f.Name] = true
	}
	for _, name := range []string{"LICENSE", "NOTICE", "CREDITS.md", "THIRD_PARTY_NOTICES.md", "icon.png"} {
		if !inBundle[name] {
			t.Errorf("%s is not in the bundle", name)
		}
	}
	want := map[string]string{"server/gocasso": "mac program", "server/gocasso.exe": "windows program"}
	for _, f := range z.File {
		content, ok := want[f.Name]
		if !ok {
			continue
		}
		delete(want, f.Name)
		r, err := f.Open()
		must(t, err)
		data, err := io.ReadAll(r)
		must(t, err)
		if string(data) != content || f.Mode().Perm() != 0o755 {
			t.Errorf("%s: %q, mode %v", f.Name, data, f.Mode())
		}
	}
	if len(want) > 0 {
		t.Errorf("not in the bundle: %v", want)
	}

	// The same input gives the same archives.
	second := o
	second.out = filepath.Join(dir, "b")
	must(t, second.run())
	for _, name := range []string{"gocasso.mcpb", skill.Name + ".zip"} {
		x, err := os.ReadFile(filepath.Join(o.out, name)) //nolint:gosec // a test
		must(t, err)
		y, err := os.ReadFile(filepath.Join(second.out, name)) //nolint:gosec // a test
		must(t, err)
		if !bytes.Equal(x, y) {
			t.Errorf("%s is not reproducible", name)
		}
	}
}

func TestReleaseNeedsEverything(t *testing.T) {
	t.Parallel()
	for _, o := range []options{
		{root: root, version: "1.2.3"},
		{root: root, version: "v1.2.3", out: "x", macos: "x", windows: "x"},
		{root: root, version: "1.2.3", out: "x", macos: "x", windows: "x", date: "today"},
	} {
		if err := o.run(); err == nil || strings.Contains(err.Error(), "no such file") {
			t.Errorf("%+v: %v", o, err)
		}
	}
}
