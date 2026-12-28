package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Recipes, examples, the documentation and the pre-commit hooks name a version of gocasso to install.
// It is the one that release-please has recorded, or before the first release the
// one that it will begin with. Nobody writes it by hand.

// pinned returns the version that recipes name.
func pinned(root string) (string, error) {
	var released map[string]string
	if err := readConfig(filepath.Join(root, ".release-please-manifest.json"), &released); err != nil {
		return "", err
	}
	version := released["."]
	if version == "" {
		var config struct {
			Packages map[string]struct {
				Initial string `json:"initial-version"`
			} `json:"packages"`
		}
		if err := readConfig(filepath.Join(root, "release-please-config.json"), &config); err != nil {
			return "", err
		}
		version = config.Packages["."].Initial
	}
	if !semantic.MatchString(version) {
		return "", fmt.Errorf("release-please has no version for the recipes, but %q", version)
	}
	return version, nil
}

func readConfig(name string, to any) error {
	data, err := os.ReadFile(name) //nolint:gosec // a development program
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, to); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// pin matches a version of gocasso that something installs: an image, with the
// engine in its tag left alone, the input of an action, or the rev of the hooks.
// Versions in prose, such as "such as 0.1.0", are not pins.
var pin = regexp.MustCompile(`(?m)(ghcr\.io/[a-z0-9-]+/gocasso:|^[ #-]*rev: v|^[ #-]*version: )[0-9]+\.[0-9]+\.[0-9]+(?:-(?:alpha|beta|rc)(?:\.[0-9]+)?)?`)

// withPins returns the files that name a version, by their path below root, with
// the given one.
func withPins(root, version string) (map[string][]byte, error) {
	names := []string{".pre-commit-hooks.yaml"}
	for _, dir := range []string{"integrations", "examples/12-ci-github-actions", "docs"} {
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if slices.Contains([]string{".yml", ".yaml", ".md"}, filepath.Ext(name)) || d.Name() == "Jenkinsfile" {
				short, err := filepath.Rel(root, name)
				names = append(names, filepath.ToSlash(short))
				return err
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	out := map[string][]byte{}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))) //nolint:gosec // a development program
		if err != nil {
			return nil, err
		}
		if pin.Match(data) {
			out[name] = pin.ReplaceAll(data, []byte("${1}"+strings.ReplaceAll(version, "$", "$$")))
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no file names a version of gocasso")
	}
	return out, nil
}
