package icons

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/png"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// These tests pass with and without the noicons tag.

// testPNG returns an image whose size tells it apart.
func testPNG(size int) *fstest.MapFile { return &fstest.MapFile{Data: transparent(size)} }

func TestOpenResolutionOrder(t *testing.T) {
	t.Parallel()
	const (
		iam     = "google_access_context_manager_access_policy" // category/security-identity
		bucket  = "google_storage_bucket"                       // unique/cloud-storage
		device  = "tv_gcp_iot_device"                           // aws/iot/iot-sensor
		ec2     = "aws_ami"                                     // compute/ec2-ami
		vm      = "azurerm_storage_account"
		unknown = "google_not_a_type"
	)
	all := fstest.MapFS{
		"gcp/unique/security-identity.png":   testPNG(1),
		"gcp/category/security-identity.png": testPNG(2),
		"gcp/unique/cloud-storage.png":       testPNG(3),
		"gcp/category/cloud-storage.png":     testPNG(4),
		"gcp/unique/iot-sensor.png":          testPNG(5),
		"aws/iot/iot-sensor.png":             testPNG(6),
		"aws/compute/ec2-ami.png":            testPNG(7),
		GenericPath:                          testPNG(8),
		BlankPath:                            testPNG(9),
	}
	for _, tc := range []struct {
		name, provider, resourceType string
		without                      string // files that are missing
		path                         string
		resolution                   Resolution
		warning                      string
	}{
		{"gcp: unique first", "gcp", iam, "", "gcp/unique/security-identity.png", ResolvedUnique, ""},
		{"gcp: then the category", "gcp", iam, "gcp/unique", "gcp/category/security-identity.png", ResolvedOwn, ""},
		{"gcp: then generic", "gcp", iam, "gcp/", GenericPath, ResolvedGeneric, ""},
		{"gcp: then blank", "gcp", iam, "g", BlankPath, ResolvedBlank, ""},
		{"gcp: a product icon", "gcp", bucket, "", "gcp/unique/cloud-storage.png", ResolvedOwn, ""},
		// Upstream takes the category from the class, not from gcp/category
		{"gcp: no category for a product icon", "gcp", bucket, "gcp/unique", GenericPath, ResolvedGeneric, ""},
		{"gcp: unique before a borrowed icon", "gcp", device, "", "gcp/unique/iot-sensor.png", ResolvedUnique, ""},
		{"gcp: a borrowed icon", "gcp", device, "gcp/", "aws/iot/iot-sensor.png", ResolvedOwn, ""},
		{"gcp: unmapped is blank, not generic", "gcp", unknown, "", BlankPath, ResolvedBlank, `no icon for "google_not_a_type"`},
		{"aws", "aws", ec2, "", "aws/compute/ec2-ami.png", ResolvedOwn, ""},
		{"aws: any case", "AWS", ec2, "", "aws/compute/ec2-ami.png", ResolvedOwn, ""},
		{"aws: no generic", "aws", ec2, "aws/", BlankPath, ResolvedBlank, ""},
		{"azure: no generic", "azure", vm, "", BlankPath, ResolvedBlank, ""},
		{"a type of another provider", "azure", ec2, "", BlankPath, ResolvedBlank, `no icon for "aws_ami"`},
		{"a box", "aws", "aws_vpc", "", BlankPath, ResolvedBlank, `no icon for "aws_vpc"`},
		{"an unknown provider", "oci", ec2, "", BlankPath, ResolvedBlank, `no icon for "aws_ami"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := fstest.MapFS{}
			for name, f := range all {
				if tc.without == "" || !strings.HasPrefix(name, tc.without) {
					files[name] = f
				}
			}
			s := NewSet(nil)
			s.files = layers{files} // instead of the embedded files
			data, meta, ok := s.Open(tc.provider, tc.resourceType)
			if meta.Path != tc.path || meta.Resolution != tc.resolution {
				t.Errorf("got %s (%d), want %s (%d)", meta.Path, meta.Resolution, tc.path, tc.resolution)
			}
			if want := tc.resolution == ResolvedOwn || tc.resolution == ResolvedUnique; ok != want {
				t.Errorf("ok = %v, want %v", ok, want)
			}
			if tc.warning == "" && meta.Warning != "" || !strings.Contains(meta.Warning, tc.warning) {
				t.Errorf("warning %q, want %q", meta.Warning, tc.warning)
			}
			if f := files[tc.path]; f != nil && !bytes.Equal(data, f.Data) {
				t.Errorf("the data is not that of %s", tc.path)
			}
			if w, h, err := PNGSize(data); err != nil || w != meta.Width || h != meta.Height {
				t.Errorf("data is %d x %d, %v; meta says %d x %d", w, h, err, meta.Width, meta.Height)
			}
		})
	}
}

func TestOverlay(t *testing.T) {
	t.Parallel()
	s := NewSet(fstest.MapFS{
		"aws/compute/ec2-ami.png":         testPNG(11),
		"azure/azure.png":                 {Data: []byte("not an image")},
		"mine/own.png":                    testPNG(12),
		"gcp/unique/networking.png":       testPNG(13),
		"aws/group/private-subnet.png":    testPNG(14),
		"aws/analytics/another/thing.txt": {Data: []byte("x")},
	})
	if _, meta, ok := s.Open("aws", "aws_ami"); !ok || meta.Width != 11 {
		t.Errorf("the overlay's icon is not used: %+v, %v", meta, ok)
	}
	if _, meta, ok := s.OpenPath("mine/own.png"); !ok || meta.Width != 12 {
		t.Errorf("a file of the overlay alone: %+v, %v", meta, ok)
	}
	if _, meta, ok := s.OpenPath("resource_images/aws/compute/ec2-ami.png"); !ok || meta.Path != "aws/compute/ec2-ami.png" {
		t.Errorf("a path as in the tables: %+v, %v", meta, ok)
	}
	if _, meta, ok := s.OpenContainer("aws", "SubnetGroup", "Private A"); !ok || meta.Width != 14 {
		t.Errorf("a box: %+v, %v", meta, ok)
	}
	// The broken file is reported, and the embedded one used
	_, meta, ok := s.OpenLogo("azure")
	if !strings.Contains(meta.Warning, "azure/azure.png") || ok != HasEmbedded() {
		t.Errorf("a broken file: %+v, %v", meta, ok)
	}
	if err := fstest.TestFS(s.FS(), "mine/own.png", "aws/compute/ec2-ami.png", "aws/analytics/another/thing.txt"); err != nil {
		t.Error(err)
	}
}

func TestBadPaths(t *testing.T) {
	t.Parallel()
	s := NewSet(nil)
	for _, name := range []string{"", ".", "/etc/passwd", "../icons.go", "aws/../aws/compute/ec2.png", "aws/compute", "aws/nope.png"} {
		data, meta, ok := s.OpenPath(name)
		if ok || meta.Resolution != ResolvedBlank || len(data) == 0 {
			t.Errorf("OpenPath(%q) = %d bytes, %+v, %v", name, len(data), meta, ok)
		}
	}
	if data, _, ok := s.OpenContainer("aws", "NoSuchClass", ""); ok || data != nil {
		t.Error("an unknown class has an image")
	}
	if data, _, ok := s.OpenContainer("aws", "SecurityGroup", ""); ok || data != nil {
		t.Error("a class without an image has one")
	}
	if data, _, ok := s.OpenLogo("oci"); ok || data != nil {
		t.Error("an unknown provider has a logo")
	}
}

func TestDataIsACopy(t *testing.T) {
	t.Parallel()
	s := NewSet(nil)
	first, _, _ := s.Open("aws", "aws_nope")
	want := bytes.Clone(first)
	clear(first)
	if second, _, _ := s.Open("aws", "aws_nope"); !bytes.Equal(second, want) {
		t.Error("changing the result changes the set")
	}
}

func TestImageInfo(t *testing.T) {
	t.Parallel()
	header := func(w, h uint32) []byte {
		data := bytes.Clone(transparent(1))
		binary.BigEndian.PutUint32(data[16:], w)
		binary.BigEndian.PutUint32(data[20:], h)
		return data
	}
	for _, tc := range []struct {
		name          string
		data          []byte
		media         string
		width, height int
	}{
		{"png", header(500, 281), "image/png", 500, 281},
		{"png without a size", header(0, 281), "", 0, 0},
		{"png with a negative size", header(1<<31, 281), "", 0, 0},
		{"cut off", transparent(1)[:30], "", 0, 0},
		{"empty", nil, "", 0, 0},
		{"svg", []byte(`<?xml version="1.0"?><svg width="512" height="256" viewBox="0 0 1 1"/>`), "image/svg+xml", 512, 256},
		{"svg without a size", []byte(`<svg viewBox="0 0 1 1"/>`), "", 0, 0},
		{"svg in other units", []byte(`<svg width="1em" height="2"/>`), "", 0, 0},
		{"svg cut off", []byte(`<svg width="1`), "", 0, 0},
	} {
		media, w, h, err := ImageInfo(tc.data)
		if tc.media == "" {
			if err == nil {
				t.Errorf("%s: no error", tc.name)
			}
			continue
		}
		if err != nil || media != tc.media || w != tc.width || h != tc.height {
			t.Errorf("%s: %s, %d x %d, %v", tc.name, media, w, h, err)
		}
	}
	// The real decoder agrees
	config, format, err := image.DecodeConfig(bytes.NewReader(transparent(256)))
	if err != nil || format != "png" || config.Width != 256 || config.Height != 256 {
		t.Errorf("the built-in blank image: %+v, %s, %v", config, format, err)
	}
}

func TestLayersErrors(t *testing.T) {
	t.Parallel()
	l := layers{fstest.MapFS{"a": testPNG(1)}, fstest.MapFS{"a/b": testPNG(2)}}
	if _, err := fs.ReadFile(l, "a"); err != nil {
		t.Errorf("a file above a directory: %v", err)
	}
	if _, err := l.ReadDir("a"); err == nil {
		t.Error("a file lists as a directory")
	}
	if _, err := l.ReadDir("nope"); err == nil {
		t.Error("a missing directory lists")
	}
	if _, err := l.Open("../a"); err == nil {
		t.Error("an invalid path opens")
	}
}

func TestFonts(t *testing.T) {
	t.Parallel()
	for _, f := range []Font{FontRegular(), FontBold()} {
		if !bytes.HasPrefix(f.Data, []byte("\x00\x01\x00\x00")) {
			t.Errorf("weight %d is not a TrueType font", f.Weight)
		}
	}
	if r, b := FontRegular(), FontBold(); r.Weight != 400 || b.Weight != 700 || bytes.Equal(r.Data, b.Data) {
		t.Error("the regular and bold fonts are mixed up")
	}
	if !strings.Contains(FontLicence(), "SIL OPEN FONT LICENSE Version 1.1") {
		t.Error("the font licence is missing")
	}
}
