package drawio

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

const (
	pageID = "gocasso" // of the diagram element; see document

	// snapshotKey is the attribute of the root cell with the last export. It is
	// what draw.io calls custom data: Edit > Edit Data with nothing selected
	// shows it, and draw.io writes it back when it saves.
	snapshotKey     = "gocassoSnapshot"
	snapshotVersion = 1
)

// snapshot is what gocasso wrote last time. What differs from it in the file
// was changed by hand.
type snapshot struct {
	Version int      `json:"v"`
	W       string   `json:"w,omitempty"`
	H       string   `json:"h,omitempty"`
	Cells   []record `json:"c"`
	// Settings and Source are the [Origin].
	Settings map[string]string `json:"g,omitempty"`
	Source   string            `json:"u,omitempty"`

	byID map[string]*record
}

// record is one cell. Long texts are hashes.
type record struct {
	ID     string `json:"i"`
	Parent string `json:"p,omitempty"` // as in the export
	In     string `json:"n,omitempty"` // as in the file, if that is another one
	Value  string `json:"l,omitempty"`
	Style  string `json:"s,omitempty"` // without the ends of a line
	Ends   string `json:"e,omitempty"`

	X      float64      `json:"x,omitempty"`
	Y      float64      `json:"y,omitempty"`
	W      float64      `json:"w,omitempty"`
	H      float64      `json:"h,omitempty"`
	Rel    bool         `json:"r,omitempty"`
	Offset [2]float64   `json:"o,omitzero"`
	Points [][2]float64 `json:"q,omitempty"`

	// Once something was arranged by hand it stays so.
	Moved bool `json:"m,omitempty"` // position, or course of a line
	Sized bool `json:"z,omitempty"`
	Taken bool `json:"t,omitempty"` // put in another parent
	Stale bool `json:"d,omitempty"` // gone from the project, but kept
}

func (r *record) geometry() shapeOf {
	s := shapeOf{at: scene.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}, relative: r.Rel, offset: scene.Point{X: r.Offset[0], Y: r.Offset[1]}}
	for _, p := range r.Points {
		s.points = append(s.points, scene.Point{X: p[0], Y: p[1]})
	}
	return s
}

// recordOf describes a cell of an export, with the geometry it has in the file.
func recordOf(f *node, g shapeOf) record {
	style, ends := splitEnds(parseStyle(f.cell.attr("style")))
	for i := range style {
		style[i].value = short(style[i].value)
	}
	r := record{ID: f.id, Parent: f.parent(), Value: short(f.label()), Style: style.String(), Ends: ends.String()}
	r.setGeometry(g)
	return r
}

func (r *record) setGeometry(g shapeOf) {
	r.X, r.Y, r.W, r.H, r.Rel = g.at.X, g.at.Y, g.at.W, g.at.H, g.relative
	r.Offset = [2]float64{g.offset.X, g.offset.Y}
	r.Points = nil
	for _, p := range g.points {
		r.Points = append(r.Points, [2]float64{p.X, p.Y})
	}
}

func (r *record) in() string {
	if r.In != "" {
		return r.In
	}
	return r.Parent
}

// short replaces a long text, such as a picture, by a hash.
func short(s string) string {
	if len(s) <= 64 {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:12])
}

// splitEnds separates the entries that fix the ends of a line.
func splitEnds(style entries) (rest, ends entries) {
	for _, e := range style {
		if strings.HasPrefix(e.name, "exit") || strings.HasPrefix(e.name, "entry") {
			ends = append(ends, e)
		} else {
			rest = append(rest, e)
		}
	}
	return rest, ends
}

// readSnapshot returns the last export, or nil if the file has none that can
// be read.
func (p *page) readSnapshot() (*snapshot, error) {
	text := p.at["0"].outer.attr(snapshotKey)
	if text == "" {
		return nil, nil //nolint:nilnil // a file without one is a normal case
	}
	s, err := decodeSnapshot(text)
	if err != nil {
		return nil, nil //nolint:nilnil,nilerr // damaged by hand: as good as none
	}
	if s.Version > snapshotVersion {
		return nil, fmt.Errorf("draw.io file: it was written by a newer gocasso (data version %d)", s.Version)
	}
	s.byID = make(map[string]*record, len(s.Cells))
	for i := range s.Cells {
		s.byID[s.Cells[i].ID] = &s.Cells[i]
	}
	return s, nil
}

func decodeSnapshot(text string) (*snapshot, error) {
	packed, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(packed)), maxModel))
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	s := &snapshot{}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	if s.Version < 1 {
		return nil, errors.New("snapshot: no version")
	}
	return s, nil
}

// writeSnapshot stores what was written in the root cell.
func (p *page) writeSnapshot(s *snapshot) error {
	s.Version = snapshotVersion
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	root := p.at["0"]
	if old := root.outer.attr(snapshotKey); old != "" {
		// Another version of Go may compress the same data to other bytes.
		if was, err := decodeSnapshot(old); err == nil && reflect.DeepEqual(was.Cells, normal(data).Cells) && was.W == s.W && was.H == s.H &&
			maps.Equal(was.Settings, s.Settings) && was.Source == s.Source {
			return nil
		}
	}
	text, err := deflate(data)
	if err != nil {
		return err
	}
	if root.outer == root.cell {
		cell := root.outer
		wrapped := &element{name: "object", changed: true, attrs: []attribute{{"label", ""}, {snapshotKey, text}, {"id", "0"}}}
		for i, c := range p.root.children {
			if c == cell {
				p.root.children[i] = wrapped
			}
		}
		cell.unset("id")
		wrapped.children = []*element{cell}
		root.outer = wrapped
		return nil
	}
	root.outer.set(snapshotKey, text)
	return nil
}

// normal is a snapshot as it is after reading it.
func normal(data []byte) *snapshot {
	s := &snapshot{}
	_ = json.Unmarshal(data, s) // we have just written it
	return s
}

// Stamp adds to a new export what [Merge] needs to tell, later, which changes
// were made by hand, and how the export was made. draw.io keeps it and does not
// show it.
func Stamp(export []byte, from Origin) ([]byte, error) {
	p, err := readPage(export)
	if err != nil {
		return nil, err
	}
	s := &snapshot{W: p.model.attr("pageWidth"), H: p.model.attr("pageHeight"), Settings: from.Settings, Source: from.Source}
	for _, n := range p.cells {
		if n.id != "0" && n.id != layer {
			s.Cells = append(s.Cells, recordOf(n, n.geometry()))
		}
	}
	if err := p.writeSnapshot(s); err != nil {
		return nil, err
	}
	return p.bytes()
}
