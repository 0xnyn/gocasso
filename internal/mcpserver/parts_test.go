package mcpserver

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	must(t, png.Encode(&b, img))
	return b.Bytes()
}

func TestPreview(t *testing.T) {
	t.Parallel()
	// A flat picture keeps the full 1568 pixels and its colours.
	flat := image.NewRGBA(image.Rect(0, 0, 3000, 1500))
	for i := range flat.Pix {
		flat.Pix[i] = 0xff
	}
	for x := range 1000 {
		for y := range 500 {
			flat.Set(x, y, color.RGBA{0x1f, 0x6f, 0xb2, 0xff})
		}
	}
	data, err := preview(t.Context(), encodePNG(t, flat))
	must(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	must(t, err)
	if got := img.Bounds().Size(); got != image.Pt(1568, 784) {
		t.Errorf("size = %v", got)
	}
	for at, want := range map[image.Point]color.RGBA{{1500, 700}: {0xff, 0xff, 0xff, 0xff}, {10, 10}: {0x1f, 0x6f, 0xb2, 0xff}} {
		if got := color.RGBAModel.Convert(img.At(at.X, at.Y)); got != want {
			t.Errorf("colour at %v = %v, want %v", at, got, want)
		}
	}
	// One that does not compress gets smaller, or is left out.
	busy := image.NewRGBA(image.Rect(0, 0, 1600, 200))
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test picture
	for x := range 1600 {
		for y := range 200 {
			busy.Set(x, y, color.RGBA{uint8(random.IntN(256)), uint8(random.IntN(256)), uint8(random.IntN(256)), 0xff}) //nolint:gosec // a byte
		}
	}
	data, err = preview(t.Context(), encodePNG(t, busy))
	must(t, err)
	if len(data) > maxPreview {
		t.Errorf("%d bytes", len(data))
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width >= 1568 {
		t.Errorf("width = %d, %v", cfg.Width, err)
	}
	// A small one is not enlarged.
	data, err = preview(t.Context(), encodePNG(t, image.NewRGBA(image.Rect(0, 0, 30, 1))))
	must(t, err)
	if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != 30 || cfg.Height != 1 {
		t.Errorf("size = %dx%d, %v", cfg.Width, cfg.Height, err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := preview(cancelled, data); err == nil {
		t.Error("cancelling has no effect")
	}
}

// What encodeYAML writes reads back the same, for all annotation files of the
// gallery and for texts that look like something else.
func TestYAMLRoundTrip(t *testing.T) {
	t.Parallel()
	check := func(name string, v *graph.Dict) {
		t.Helper()
		text := encodeYAML(v)
		back, err := annot.DecodeYAML(text)
		if err != nil {
			t.Errorf("%s: %v\n%s", name, err, text)
			return
		}
		if a, b := graph.PyRepr(v), graph.PyRepr(back); a != b {
			t.Errorf("%s:\n%s\nreads back as\n%s", name, a, b)
		}
	}
	files, err := filepath.Glob("../../testdata/render/annotations/*.yml")
	if err != nil || len(files) < 50 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // a test
		must(t, err)
		v, err := annot.DecodeYAML(data)
		must(t, err)
		check(filepath.Base(file), v.(*graph.Dict))
	}
	odd := &graph.Dict{}
	for i, s := range []string{
		"", " ", "yes", "No", "null", "~", "1", "1.5", "1e3", "0x1f", "12:30", "2026-12-23", "- x", "a: b", "a #b", "#x", "'q'", `"q"`, "[x]", "{x}",
		"multi\nline", "tab\there", "ünïcode 図", "😀", "a -> b", "10.0.0.0/16", "trailing ", "x:", "%x", "@x", "`x`", "&x", "*x", "!x", "|", ">", "=", "\x01", "\u2028", "\u0085", "\u007f", "\ufeff",
	} {
		odd.Set("k"+string(rune('A'+i)), graph.Str(s))
		odd.Set(s, graph.NewList(graph.Str(s), graph.Bool(true), graph.Int(3), graph.NewList(), &graph.Dict{}))
	}
	nested := &graph.Dict{}
	nested.Set("list", graph.NewList(odd, odd))
	nested.Set("empty", &graph.Dict{})
	nested.Set("none", nil)
	check("odd texts", nested)
}

func TestDesktopCommands(t *testing.T) {
	t.Parallel()
	const file = "/out/a.png"
	for name, tt := range map[string]struct {
		d      Desktop
		reveal bool
		want   []string
	}{
		"macOS":           {Desktop{System: "darwin"}, false, []string{"open", file}},
		"macOS, reveal":   {Desktop{System: "darwin"}, true, []string{"open", "-R", file}},
		"Linux":           {Desktop{System: "linux"}, false, []string{"xdg-open", file}},
		"Linux, reveal":   {Desktop{System: "linux"}, true, []string{"xdg-open", filepath.Dir(file)}},
		"WSL":             {Desktop{System: "linux", WSL: true}, false, []string{"wslview", file}},
		"Windows":         {Desktop{System: "windows"}, false, []string{"rundll32", "url.dll,FileProtocolHandler", file}},
		"Windows, reveal": {Desktop{System: "windows"}, true, []string{"rundll32", "url.dll,FileProtocolHandler", filepath.Dir(file)}},
	} {
		if got := tt.d.command(file, tt.reveal); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// The opener is a script here, so nothing appears on the desktop.
func TestDesktopReportsFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	d := Desktop{System: "linux"}
	script := func(text string) {
		must(t, os.WriteFile(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\n"+text+"\n"), 0o700)) //nolint:gosec // it has to be executable
	}
	script("echo no application >&2; exit 3")
	if _, err := exec.LookPath("xdg-open"); err != nil {
		t.Skip(err)
	}
	if err := d.Open(t.Context(), "/x.drawio", false); err == nil || !strings.Contains(err.Error(), "no application") {
		t.Errorf("Open = %v", err)
	}
	script(`test "$1" = "/a b&c.png"`)
	if err := d.Open(t.Context(), "/a b&c.png", false); err != nil {
		t.Errorf("Open = %v", err)
	}
}

// test_view_is_self_contained_and_escapes_content
func TestViewIsSelfContained(t *testing.T) {
	t.Parallel()
	v, err := newView("1.2.3")
	must(t, err)
	for _, bad := range []string{"http://", "https://", "innerHTML", "eval(", "document.write", "fetch(", "XMLHttpRequest", "__VERSION__"} {
		if strings.Contains(v.html, bad) {
			t.Errorf("the page has %q", bad)
		}
	}
	for _, part := range []string{
		"ui/initialize", "ui/notifications/initialized", "ui/notifications/tool-result", "ui/notifications/size-changed", "tools/call",
		`"2026-01-26"`, `"1.2.3"`, "can no longer reach gocasso", `id="toast"`, "Graph JSON", "Annotations",
	} {
		if !strings.Contains(v.html, part) {
			t.Errorf("the page lacks %q", part)
		}
	}
	// test_view_uri_changes_with_the_view
	other, err := newView("1.2.4")
	must(t, err)
	if v.uri == other.uri || !strings.HasPrefix(v.uri, "ui://gocasso/diagram-") {
		t.Errorf("addresses: %s, %s", v.uri, other.uri)
	}
}

// test_next_step_offers_what_fits
func TestNextStep(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		flows, labels, design, pages bool
		want                         []string
	}{
		{false, false, true, true, []string{"flow", "terraform"}},
		{false, true, true, true, []string{"flow", "terraform", "carry"}},
		{true, false, true, true, []string{"terraform", "carry"}},
		{true, true, true, true, []string{"terraform", "carry"}},
		{false, false, false, true, []string{"flow", "interactive"}},
		{true, false, false, true, []string{"interactive"}},
		{false, false, false, false, []string{"flow"}},
		{true, false, false, false, nil},
	} {
		step := nextStep(tt.flows, tt.labels, tt.design, tt.pages)
		var got []string
		for _, m := range [][2]string{
			{"flow", "numbered steps with a legend"},
			{"terraform", "to write Terraform"},
			{"carry", "terravision.yml"},
			{"interactive", "generate_interactive_html"},
		} {
			if strings.Contains(step, m[1]) {
				got = append(got, m[0])
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%+v offers %v", tt, got)
		}
	}
	// test_interactive_page_offers_the_options_not_yet_used
	both, one := pageNextStep(false, false), pageNextStep(true, false)
	if !strings.Contains(both, "statefile") || !strings.Contains(both, "security") || !strings.Contains(both, "never open or paste the state") {
		t.Error(both)
	}
	if strings.Contains(one, "statefile") || !strings.Contains(one, "security") {
		t.Error(one)
	}
	if done := pageNextStep(true, true); strings.Contains(done, "one line offering") {
		t.Error(done)
	}
}
