// Command icongen decides which images the renderers can need, keeps exactly
// those in assets/icons, and writes assets/icons/manifest.json and
// docs/reference/icons.md.
//
// Without a mode it works from committed files only, so CI can run it: it
// takes the icon and rule tables, and what the other modes recorded in
// tools/icongen/sources.json, checks assets/icons against them, and writes the
// manifest and the page. Run
//
//	go generate ./internal/icons
//
// after the tables change. The other modes change what is recorded:
//
//	go run -tags noicons ./tools/icongen -reference reference/terravision-0.60
//
// copies the images from a TerraVision checkout. Needed when a table names an
// image that is not in assets/icons, and for a new version of the reference.
//
//	go run -tags noicons ./tools/icongen -from-vendor
//
// downloads the vendors' packs, checks them against the hashes in packs.go, and
// records which file of a pack each icon was made from. It does not write
// icons: see vendor.go.
//
// The noicons tag lets the generator run while assets/icons is incomplete.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

const (
	iconsDir     = "assets/icons"
	manifestFile = iconsDir + "/manifest.json"
	docsFile     = "docs/reference/icons.md"
	sourcesFile  = "tools/icongen/sources.json"
)

func main() {
	root := flag.String("root", ".", "repository root `directory`")
	reference := flag.String("reference", "", "copy the images from this TerraVision `checkout`")
	vendor := flag.Bool("from-vendor", false, "record which file of the vendors' packs each icon was made from")
	packs := flag.String("packs", "", "keep downloaded packs in this `directory` (default ROOT/.tools/dl/icon-packs)")
	flag.Parse()
	if *packs == "" {
		*packs = filepath.Join(*root, ".tools/dl/icon-packs")
	}
	if err := run(*root, *reference, *vendor, *packs); err != nil {
		fmt.Fprintln(os.Stderr, "icongen:", err)
		os.Exit(1)
	}
}

func run(root, reference string, vendor bool, packs string) error {
	tables, err := loadTables()
	if err != nil {
		return err
	}
	if reference != "" {
		if err := syncReference(root, reference, tables); err != nil {
			return fmt.Errorf("reference: %w", err)
		}
	}
	if vendor {
		if err := syncVendor(context.Background(), root, packs); err != nil {
			return fmt.Errorf("vendor packs: %w", err)
		}
	}
	files, err := generate(root, tables)
	if err != nil {
		return err
	}
	for name, content := range files {
		if err := writeIfChanged(root, name, content); err != nil {
			return err
		}
	}
	return nil
}

// generate returns the content of the output files by path from the root.
func generate(root string, t *tables) (map[string][]byte, error) {
	src, err := readSources(root)
	if err != nil {
		return nil, err
	}
	needed, err := t.needed(src.Reference.Renderer)
	if err != nil {
		return nil, err
	}
	m, err := buildManifest(root, needed, src)
	if err != nil {
		return nil, err
	}
	content, err := encodeJSON(m)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		manifestFile: content,
		docsFile:     document(m, src, t),
	}, nil
}

// writeIfChanged leaves a file that is up to date alone, to keep the build
// cache warm.
func writeIfChanged(root, name string, content []byte) error {
	if old, err := fs.ReadFile(os.DirFS(root), name); err == nil && bytes.Equal(old, content) {
		return nil
	}
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // G301: source directories, readable by everyone
		return err
	}
	return os.WriteFile(file, content, 0o644) //nolint:gosec // G306: source files, readable by everyone
}

// assetFiles lists the images in assets/icons, as paths from there.
func assetFiles(root string) ([]string, error) {
	var out []string
	err := fs.WalkDir(os.DirFS(filepath.Join(root, iconsDir)), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && path != "manifest.json" && d.Name() != ".DS_Store" {
			out = append(out, path)
		}
		return nil
	})
	slices.Sort(out)
	return out, err
}
