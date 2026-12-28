package main

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// pack is a vendor's icon pack.
type pack struct {
	id       string
	provider string
	url      string
	sha256   string
	// about is the version or date, for people.
	about string
}

// packs returns the pinned packs: the ones that the reference's
// scripts/import_icons.py made its images from. To move to a newer pack, change
// the URL and hash here and run with -from-vendor.
func packs() []pack {
	return []pack{
		{
			id: "aws-2026-07-31", provider: "aws",
			url:    "https://d1.awsstatic.com/onedam/marketing-channels/website/public/shared/architecture-icon-release/Icon-package_07312026.5846e92413caa21490223536cc97f1269e44fa92.zip",
			sha256: "d2d166c453526471749d520e0db022c459abef759d2946cf2dd1d1c992dc6526",
			about:  "AWS Architecture Icons, package of 31 July 2026",
		},
		{
			id: "azure-v24", provider: "azure",
			url:    "https://arch-center.azureedge.net/icons/Azure_Public_Service_Icons_V24.zip",
			sha256: "921594ccd1bf3d9c0a1bd7b6d924e050551a59342f2b353bb74bdcf761c35141",
			about:  "Azure architecture icons V24, files dated 8 July 2026",
		},
		// Google's names carry no version: a new release has the same URL, and
		// then the hash no longer matches
		{
			id: "gcp-category", provider: "gcp",
			url:    "https://services.google.com/fh/files/misc/category-icons.zip",
			sha256: "e5bc3abd3527dc2500e9bff7f15870783e2c764129c49b7cd4c1b4e105345002",
			about:  "Google Cloud product category icons, files dated December 2024 to July 2025",
		},
		{
			id: "gcp-core-products", provider: "gcp",
			url:    "https://services.google.com/fh/files/misc/core-products-icons.zip",
			sha256: "6531a10f58bc599c24d9a455d81dd757c1a03c3c43da9cddf639b859c1c1eece",
			about:  "Google Cloud core product icons, files dated November 2024 to July 2025",
		},
	}
}

// checkPackURLs fails if the reference imports other packs than the pinned
// ones.
func checkPackURLs(ref fs.FS) error {
	const script = "scripts/import_icons.py"
	source, err := fs.ReadFile(ref, script)
	if err != nil {
		return err
	}
	var theirs, ours []string
	for _, m := range regexp.MustCompile(`"(https://[^"]+\.zip)"`).FindAllSubmatch(source, -1) {
		theirs = append(theirs, string(m[1]))
	}
	for _, p := range packs() {
		ours = append(ours, p.url)
	}
	slices.Sort(theirs)
	slices.Sort(ours)
	if !slices.Equal(theirs, ours) {
		return fmt.Errorf("%s imports these packs, not the ones in packs.go:\n%s", script, strings.Join(theirs, "\n"))
	}
	return nil
}
