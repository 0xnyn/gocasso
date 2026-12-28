package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Every version of gocasso that a recipe, an example or a hook installs is the one
// of release-please.
func TestPinsAreCurrent(t *testing.T) {
	t.Parallel()
	version, err := pinned(root)
	must(t, err)
	files, err := withPins(root, version)
	must(t, err)
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(root, name)) //nolint:gosec // a test
		must(t, err)
		if !bytes.Equal(got, want) {
			t.Errorf("%s installs another version than %s; run go generate ./tools/manifestgen", name, version)
		}
	}
	for _, name := range []string{
		".pre-commit-hooks.yaml", "integrations/ci/azure-pipelines.yml", "integrations/ci/bitbucket-pipelines.yml", "integrations/ci/circleci.yml",
		"integrations/ci/gitlab-ci.yml", "integrations/ci/Jenkinsfile", "integrations/github-action/README.md",
		"integrations/github-action/examples/commit.yml", "integrations/pre-commit/README.md", "integrations/setup-action/README.md",
		"examples/12-ci-github-actions/pull-request.yml", "examples/12-ci-github-actions/pre-commit-config.yaml",
		"docs/workflows/ci/gitlab.md", "docs/workflows/ci/pre-commit.md",
	} {
		if files[name] == nil {
			t.Errorf("no version was found in %s", name)
		}
	}
	// An image that is written in a way that the pattern does not know.
	image := regexp.MustCompile(`ghcr\.io/[a-z0-9-]+/gocasso:(\S*)`)
	for name, data := range files {
		for _, ref := range image.FindAllSubmatch(data, -1) {
			if !bytes.HasPrefix(ref[1], []byte(version)) {
				t.Errorf("%s: %s", name, ref[0])
			}
		}
	}
}

func TestWithPins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, text string) {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750))
		must(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	write("examples/12-ci-github-actions/none.yml", "version: 2.1\n")
	write("docs/none.md", "# No version\n")
	write("integrations/a.sh", "ghcr.io/0xnyn/gocasso:0.1.0")
	write(".pre-commit-hooks.yaml", "entry: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1 draw\nminimum_pre_commit_version: \"3.2.0\"\n")
	write("integrations/ci.yml", "image: ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform\n  # rev: v0.1.0\n  version: 0.1.0\n  engine-version: 1.2.3\n# such as 0.1.0\n")
	files, err := withPins(dir, "1.2.0-rc.2")
	must(t, err)
	if len(files) != 2 {
		t.Errorf("%d files", len(files))
	}
	for name, want := range map[string]string{
		".pre-commit-hooks.yaml": "entry: ghcr.io/0xnyn/gocasso:1.2.0-rc.2 draw\nminimum_pre_commit_version: \"3.2.0\"\n",
		"integrations/ci.yml":    "image: ghcr.io/0xnyn/gocasso:1.2.0-rc.2-terraform\n  # rev: v1.2.0-rc.2\n  version: 1.2.0-rc.2\n  engine-version: 1.2.3\n# such as 0.1.0\n",
	} {
		if string(files[name]) != want {
			t.Errorf("%s: %s", name, files[name])
		}
	}

	write(".release-please-manifest.json", "{}")
	write("release-please-config.json", `{"packages": {".": {"initial-version": "0.1.0-alpha.1"}}}`)
	if v, err := pinned(dir); v != "0.1.0-alpha.1" || err != nil {
		t.Errorf("before a release: %q, %v", v, err)
	}
	write(".release-please-manifest.json", `{".": "0.2.0"}`)
	if v, err := pinned(dir); v != "0.2.0" || err != nil {
		t.Errorf("after a release: %q, %v", v, err)
	}
	write(".release-please-manifest.json", `{".": "latest"}`)
	if _, err := pinned(dir); err == nil {
		t.Error("a version that is none was accepted")
	}
}
