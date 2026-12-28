package build

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene"
)

func TestSourceLabel(t *testing.T) {
	t.Parallel()
	const home, cwd = "/Users/jane", "/Users/jane/work/shop"
	for _, tt := range []struct{ source, cwd, want string }{
		// In the working directory.
		{".", cwd, "."},
		{"./infra", cwd, "./infra"},
		{"shop.tvg.json", cwd, "shop.tvg.json"},
		{"/Users/jane/work/shop/infra/prod", cwd, "infra/prod"},
		{"/Users/jane/work/shop", cwd, "."},
		{"/Users/jane/x/y/z", home, "x/y/z"},
		{"/srv/ci/build/infra", "/srv/ci", "build/infra"},
		// Elsewhere.
		{"/Users/jane/work/other/infra", cwd, "other/infra"},
		{"/Users/jane/work/shop-two", cwd, "work/shop-two"},
		{"../other/infra", cwd, "other/infra"},
		{"../../../jane/shop", cwd, "~/shop"},
		{"..", cwd, "~/work"},
		{"../..", cwd, "~"},
		{"/Users/jane", cwd, "~"},
		{"/Users/jane/shop", "/", "~/shop"},
		{"/Users/jane/a/b/c", "/Users", "b/c"},
		{"~/shop", cwd, "~/shop"},
		{"/Users/joe/shop", cwd, "~/shop"},
		{"/home/joe/shop", cwd, "~/shop"},
		{"/root/shop", cwd, "~/shop"},
		{"/homework/shop", cwd, "homework/shop"},
		{"/tmp/a/b", cwd, "a/b"},
		{"/tmp", cwd, "tmp"},
		{`C:\Users\jane\shop`, "", "~/shop"},
		{`C:\dev\clients\shop`, "", "clients/shop"},
		{"file:///Users/jane/shop", cwd, "~/shop"},
		{"git::/Users/jane/shop", cwd, "git::~/shop"},
		// URLs.
		{"https://github.com/o/r//infra?ref=v1", cwd, "https://github.com/o/r//infra?ref=v1"},
		{"https://jane:secret@example.com/o/r.git", cwd, "https://example.com/o/r.git"},
		{"https://ghp_token@github.com/o/r", cwd, "https://github.com/o/r"},
		{"git::ssh://git@github.com/o/r?ref=v1&sshkey=c2VjcmV0", cwd, "git::ssh://git@github.com/o/r?ref=v1"},
		{"git::ssh://git:secret@github.com/o/r", cwd, "git::ssh://github.com/o/r"},
		{"https://jane:se%cret@example.com/r?x=secret", cwd, "https://example.com/r"},
		{"git@github.com:o/r.git", cwd, "git@github.com:o/r.git"},
		{"jane:secret@example.com:o/r", cwd, "example.com:o/r"},
	} {
		got := labelOf(tt.source, tt.cwd, home)
		if got != tt.want {
			t.Errorf("%s from %s: %q, want %q", tt.source, tt.cwd, got, tt.want)
		}
		if strings.Contains(got, "jane") || strings.Contains(got, "joe") || strings.Contains(got, "secret") {
			t.Errorf("%s from %s: %q says too much", tt.source, tt.cwd, got)
		}
	}
}

// The footer is the only place from which a source gets into any format.
func TestFooterHasNoHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	g := graph.NewGraph()
	g.SetLinks("aws_vpc.a", "aws_instance.i")
	g.SetLinks("aws_instance.i")
	s, err := Build(&enrich.State{Graph: g, Meta: &graph.Dict{}}, Options{Footer: Footer{Generator: "g", Source: filepath.Join(home, "shop")}})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, it := range s.Footer.Items {
		if x, ok := it.(scene.Text); ok {
			texts = append(texts, x.S)
		}
	}
	if got := strings.Join(texts, "|"); got != "g|Source:|~/shop" {
		t.Errorf("footer %q", got)
	}
}
