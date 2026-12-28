package html

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/render/svg"
	"github.com/0xnyn/gocasso/internal/scene"
)

var (
	//go:embed assets/page.html
	pageHTML string
	//go:embed assets/page.css
	pageCSS string
	//go:embed assets/page.js
	pageJS string
	//go:embed assets/d3.min.js
	d3JS string
	//go:embed assets/d3.LICENSE
	d3License string
)

// Renderer writes the interactive page.
type Renderer struct {
	// Generator names the program in the page; "" writes none.
	Generator string
	// State is what the scene was built from. Its attributes go into the
	// details. Without one the page has only names and arrows.
	State *enrich.State
	// Redactor hides secrets. If it is nil, one is made from the state.
	Redactor *redact.Redactor
	// Overlays are facts to add to the resources.
	Overlays []overlay.Overlay
	// Signs are the marks of overlays, by the ID of the overlay. The page shows
	// those of one at a time. Without any it shows the marks in the scene.
	Signs map[string]Signs
}

// Signs is what an overlay shows on the diagram.
type Signs struct {
	// Marks are by node, such as the result of [overlay.PlacedPlan.Marks].
	Marks map[string]overlay.Mark
	// NotDrawn is what the overlay knows about resources that no node shows.
	NotDrawn []NotDrawn
}

// NotDrawn is a resource that is not on the diagram, and a word about it, such
// as "delete".
type NotDrawn struct{ Address, Note string }

var _ render.Renderer = Renderer{}

// notice is shown in a page with secrets.
const notice = `<div id="ui-notice" role="alert">This page shows sensitive values: passwords, keys and scripts are not hidden. Do not share it.</div>
`

// Render implements [render.Renderer].
func (r Renderer) Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("write HTML: %w", err)
	}
	if r.State == nil {
		r.State = &enrich.State{}
	}
	if r.Redactor == nil {
		r.Redactor = overlay.NewRedactor(r.State, false)
	}
	s = withoutSecrets(s, r.Redactor)
	if len(r.Signs) > 0 { // the script draws them, and their legend
		s.MarkLegend = scene.Block{}
		for i := range s.Boxes {
			s.Boxes[i].Mark = scene.Mark{}
		}
		s.Edges = slices.Clone(s.Edges)
		for i := range s.Edges {
			s.Edges[i].Mark = scene.Mark{}
		}
	}
	var picture bytes.Buffer
	if err := (svg.Renderer{Generator: r.Generator}).Render(ctx, &picture, s, g); err != nil {
		return err
	}
	d, err := r.data(s, g)
	if err != nil {
		return fmt.Errorf("write HTML: %w", err)
	}
	// json.Marshal writes <, >, &, U+2028 and U+2029 as \u escapes, so no value
	// can end the script element that holds the data.
	data, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("write HTML: %w", err)
	}
	warning := ""
	if r.Redactor.Show {
		warning = notice
	}
	d3 := "/*\n" + d3License + "*/\n" + d3JS
	// The replacer goes over the template once: "{{DATA}}" in a title stays text.
	page := strings.NewReplacer(
		"{{CSP}}", policy(pageCSS, d3, pageJS),
		"{{GENERATOR}}", html.EscapeString(r.Generator),
		"{{TITLE}}", html.EscapeString(d.Title),
		"{{CSS}}", pageCSS,
		"{{NOTICE}}", warning,
		"{{SVG}}", picture.String(),
		"{{DATA}}", string(data),
		"{{D3}}", d3,
		"{{JS}}", pageJS,
	)
	if _, err := page.WriteString(w, pageHTML); err != nil {
		return fmt.Errorf("write HTML: %w", err)
	}
	return nil
}

// policy is the Content-Security-Policy. It allows exactly the styles and
// scripts of this page, pictures within it, and nothing else: no network, no
// forms, no scripts in attributes.
func policy(css string, scripts ...string) string {
	hash := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	var js strings.Builder
	for _, s := range scripts {
		js.WriteString(hash(s))
	}
	return "default-src 'none'; img-src data:; style-src" + hash(css) + "; script-src" + js.String() + "; base-uri 'none'; form-action 'none'"
}

// withoutSecrets returns a scene without known secrets in the labels of its
// boxes, which can show attributes such as a name. The scene is shared with
// other formats, so it is copied where it changes. Titles, arrows and flows are
// the user's own words and stay.
func withoutSecrets(s *scene.Scene, r *redact.Redactor) *scene.Scene {
	out := *s
	out.Boxes = make([]scene.Box, len(s.Boxes))
	items := func(list []scene.Item) []scene.Item {
		clean := make([]scene.Item, len(list))
		for i, it := range list {
			if t, ok := it.(scene.Text); ok {
				t.S = r.Known(t.S)
				it = t
			}
			clean[i] = it
		}
		return clean
	}
	for i, b := range s.Boxes {
		// In a drawing with addresses, a weak secret may be part of a name.
		if !strings.Contains(b.Name, strings.TrimSpace(b.Label)) {
			b.Label = r.Known(b.Label)
			b.Items = items(b.Items)
			b.Title.Items = items(b.Title.Items)
		}
		out.Boxes[i] = b
	}
	return &out
}
