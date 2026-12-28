//go:build !noicons

package icons

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"slices"
	"testing"
	"testing/fstest"
)

// manifestFile is assets/icons/manifest.json, as far as these tests need it.
type manifestFile struct {
	Files []struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
		Bytes  int    `json:"bytes"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		UsedBy struct {
			Types   []string `json:"types"`
			Classes []string `json:"classes"`
		} `json:"used_by"`
	} `json:"files"`
}

func readManifest(t *testing.T) manifestFile {
	t.Helper()
	data, err := os.ReadFile("../../assets/icons/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifestFile
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestEmbeddedFilesMatchManifest checks that the binary has the files of the
// manifest, unchanged, and no others.
func TestEmbeddedFilesMatchManifest(t *testing.T) {
	t.Parallel()
	files := NewSet(nil).FS()
	var listed, have []string
	for _, f := range readManifest(t).Files {
		listed = append(listed, f.Path)
		data, err := fs.ReadFile(files, f.Path)
		if err != nil {
			t.Error(err)
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != f.SHA256 || len(data) != f.Bytes {
			t.Errorf("%s is not the file in the manifest", f.Path)
		}
		if _, w, h, err := ImageInfo(data); err != nil || w != f.Width || h != f.Height {
			t.Errorf("%s is %d x %d, %v; the manifest says %d x %d", f.Path, w, h, err, f.Width, f.Height)
		}
	}
	if err := fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			have = append(have, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(listed)
	if !slices.Equal(have, listed) {
		t.Errorf("%d files embedded, %d in the manifest", len(have), len(listed))
	}
	if err := fstest.TestFS(files, listed...); err != nil {
		t.Error(err)
	}
}

// TestEveryTypeHasItsIcon checks the whole tables: each type opens as the file
// that the manifest lists for it, with nothing substituted.
func TestEveryTypeHasItsIcon(t *testing.T) {
	t.Parallel()
	s := NewSet(nil)
	want := map[string]string{} // type or provider/class -> path
	for _, f := range readManifest(t).Files {
		for _, u := range slices.Concat(f.UsedBy.Types, f.UsedBy.Classes) {
			want[u] = f.Path
		}
	}
	for _, provider := range []string{"aws", "azure", "gcp"} {
		tbl := table(t, provider)
		for _, i := range tbl.Icons {
			if slices.Contains(ExtraTypes(), i.Type) {
				continue // not in the manifest; see TestExtraIcons
			}
			_, meta, ok := s.Open(provider, i.Type)
			if !ok || meta.Resolution != ResolvedOwn || meta.Path != want[i.Type] || meta.Warning != "" {
				t.Errorf("%s opens as %+v, %v; the manifest says %s", i.Type, meta, ok, want[i.Type])
			}
			if path, _ := tbl.IconPath(i.Type); path != referenceRoot+meta.Path {
				t.Errorf("%s: IconPath says %s, Open %s", i.Type, path, meta.Path)
			}
		}
		for i := range tbl.ContainerClasses {
			c := &tbl.ContainerClasses[i]
			for _, image := range c.Images() {
				if _, _, ok := s.OpenPath(image); !ok {
					t.Errorf("%s: %s is missing", c.Class, image)
				}
			}
			_, _, ok := s.OpenContainer(provider, c.Class, "")
			if _, listed := want[provider+"/"+c.Class]; ok != listed {
				t.Errorf("%s/%s has an image: %v; in the manifest: %v", provider, c.Class, ok, listed)
			}
		}
	}
}

func TestNamedImages(t *testing.T) {
	t.Parallel()
	s := NewSet(nil)
	for _, path := range []string{BlankPath, GenericPath, FooterLogoPath, FaviconPath} {
		if _, meta, ok := s.OpenPath(path); !ok || meta.Path != path {
			t.Errorf("%s: %+v, %v", path, meta, ok)
		}
	}
	for provider, want := range map[string]string{
		"aws": "aws/group/cloud-logo.png", "azure": "azure/azure.png", "gcp": "gcp/gcp_white.png",
	} {
		if _, meta, ok := s.OpenLogo(provider); !ok || meta.Path != want {
			t.Errorf("the %s logo is %+v, %v", provider, meta, ok)
		}
	}
	for label, want := range map[string]string{
		"Public A": "aws/group/public-subnet.png", "Private A": "aws/group/private-subnet.png",
	} {
		if _, meta, ok := s.OpenContainer("aws", "SubnetGroup", label); !ok || meta.Path != want {
			t.Errorf("subnet %q has %+v, %v", label, meta, ok)
		}
	}
}
