//go:build noicons

package icons

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

// TestWithoutIcons checks that every lookup gives a blank image, and does not
// warn about each file that this build leaves out.
func TestWithoutIcons(t *testing.T) {
	t.Parallel()
	if HasEmbedded() {
		t.Fatal("the noicons tag has no effect")
	}
	s := NewSet(nil)
	blank := func(what string, data []byte, meta Meta, ok bool) {
		t.Helper()
		if ok || meta.Resolution != ResolvedBlank || meta.Path != BlankPath || meta.Warning != "" ||
			meta.MediaType != "image/png" || meta.Width != 256 || meta.Height != 256 {
			t.Errorf("%s: %+v, %v", what, meta, ok)
		}
		if w, h, err := PNGSize(data); err != nil || w != 256 || h != 256 {
			t.Errorf("%s: %d x %d, %v", what, w, h, err)
		}
	}
	for _, provider := range []string{"aws", "azure", "gcp"} {
		for _, i := range table(t, provider).Icons {
			data, meta, ok := s.Open(provider, i.Type)
			blank(i.Type, data, meta, ok)
		}
		data, meta, ok := s.OpenLogo(provider)
		blank(provider+" logo", data, meta, ok)
	}
	data, meta, ok := s.OpenPath(FooterLogoPath)
	blank("footer logo", data, meta, ok)
	if _, meta, ok := s.Open("aws", "aws_nope"); ok || meta.Warning == "" {
		t.Errorf("an unmapped type: %+v, %v", meta, ok)
	}
	if entries, err := fs.ReadDir(s.FS(), "."); err != nil || len(entries) != 0 {
		t.Errorf("the file system has %v, %v", entries, err)
	}
	if err := fstest.TestFS(s.FS()); err != nil {
		t.Error(err)
	}
}
