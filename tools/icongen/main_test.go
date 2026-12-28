package main

import (
	"bytes"
	"io/fs"
	"os"
	"testing"

	"github.com/0xnyn/gocasso/internal/icons"
)

// TestOutputIsCurrent fails if a committed file is not what the generator
// writes now, or if assets/icons does not have exactly the needed images.
func TestOutputIsCurrent(t *testing.T) {
	t.Parallel()
	const root = "../.."
	tables, err := loadTables()
	if err != nil {
		t.Fatal(err)
	}
	files, err := generate(root, tables)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := fs.ReadFile(os.DirFS(root), name)
		if err != nil {
			t.Error(err)
		} else if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date; run go generate ./internal/icons", name)
		}
	}
}

// TestRendererImages checks that the paths package icons has for images that no
// table names are the ones found in the reference.
func TestRendererImages(t *testing.T) {
	t.Parallel()
	src, err := readSources("../..")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"blank": icons.BlankPath, "gcp-generic": icons.GenericPath,
		"footer-logo": icons.FooterLogoPath, "html-favicon": icons.FaviconPath,
	}
	if len(src.Reference.Renderer) != len(want) {
		t.Errorf("the reference loads %d images by name, package icons has %d", len(src.Reference.Renderer), len(want))
	}
	for _, r := range src.Reference.Renderer {
		if want[r.Role] != r.Path {
			t.Errorf("%s is %s in the reference and %s in package icons", r.Role, r.Path, want[r.Role])
		}
	}
}

// TestPinnedPacks checks that what was recorded is from the packs pinned now.
func TestPinnedPacks(t *testing.T) {
	t.Parallel()
	src, err := readSources("../..")
	if err != nil {
		t.Fatal(err)
	}
	pinned := packs()
	if len(src.Vendor.Packs) != len(pinned) {
		t.Fatalf("%d packs recorded, %d pinned; run with -from-vendor", len(src.Vendor.Packs), len(pinned))
	}
	for i, p := range pinned {
		if r := src.Vendor.Packs[i]; r.ID != p.id || r.URL != p.url || r.SHA256 != p.sha256 {
			t.Errorf("%s is recorded as %+v; run with -from-vendor", p.id, r)
		}
	}
}

func TestImportedAs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ provider, member, folder, name, kind string }{
		// The examples in scripts/import_icons.py
		{"aws", "Architecture-Service-Icons_07312026/Arch_Networking-Content-Delivery/64/Arch_AWS-Direct-Connect_64.svg", "networking-content-delivery", "direct-connect", "service"},
		{"azure", "Azure_Public_Service_Icons/Icons/ai + machine learning/00028-icon-service-Batch-AI.svg", "ai-machine-learning", "batch-ai", "service"},
		{"gcp", "Unique Icons/Cloud Storage/SVG/Cloud_Storage-512-color.svg", "unique", "cloud-storage", "unique"},
		{"aws", "Resource-Icons_07312026/Res_Compute/Res_Amazon-EC2_Elastic-IP-Address_48.svg", "compute", "ec2-elastic-ip-address", "resource"},
		{"aws", "Resource-Icons_07312026/Res_General-Icons/Res_48_Light/Res_User_48_Light.svg", "general-icons", "user", "resource"},
		{"aws", "Resource-Icons_07312026/Res_General-Icons/Res_48_Dark/Res_User_48_Dark.svg", "", "", ""},
		{"aws", "Architecture-Service-Icons_07312026/Arch_Compute/32/Arch_AWS-Lambda_32.svg", "", "", ""},
		{"aws", "Architecture-Service-Icons_07312026/Arch_Compute/64/Arch_AWS-Lambda_64.png", "", "", ""},
		{"gcp", "Unique Icons/Cloud Storage/PNG/Cloud_Storage-512-color.png", "", "", ""},
	} {
		got, ok := importedAs(tc.provider, tc.member)
		if got.folder != tc.folder || got.name != tc.name || got.kind != tc.kind || ok != (tc.kind != "") {
			t.Errorf("%s becomes %+v, %v", tc.member, got, ok)
		}
	}
}

func TestNameIcons(t *testing.T) {
	t.Parallel()
	got, err := nameIcons([]packMember{
		{member: "Res_Amazon-EC2_Auto-Scaling_48.svg", folder: "compute", name: "ec2-auto-scaling", kind: "resource"},
		{member: "Arch_Amazon-EC2-Auto-Scaling_64.svg", folder: "compute", name: "ec2-auto-scaling", kind: "service"},
		{member: "00400-icon-service-Workspaces.svg", folder: "other", name: "workspaces", kind: "service"},
		{member: "00330-icon-service-Workspaces.svg", folder: "other", name: "workspaces", kind: "service"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, member := range map[string]string{
		"compute/ec2-auto-scaling":          "Arch_Amazon-EC2-Auto-Scaling_64.svg",
		"compute/ec2-auto-scaling-resource": "Res_Amazon-EC2_Auto-Scaling_48.svg",
		"other/workspaces":                  "00330-icon-service-Workspaces.svg",
		"other/workspaces-00400":            "00400-icon-service-Workspaces.svg",
	} {
		if got[key].member != member {
			t.Errorf("%s is %q, want %q", key, got[key].member, member)
		}
	}
}
