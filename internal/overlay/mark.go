package overlay

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Mark is a small sign on a node, for overlays that say something else than how
// many findings there are; those have a [Badge]. Every output format can draw
// it: a short text on a colour.
type Mark struct {
	// Text is at most a few characters: "+", "~", "$131". It is empty for a node
	// that the overlay knows and that needs no sign.
	Text string
	// Tone chooses the colour.
	Tone Tone
	// Title is the same in words, for a tooltip and for screen readers.
	Title string
}

// Tone says what the colour of a [Mark] stands for. The colours themselves
// belong to the output formats.
type Tone string

// The tones.
const (
	ToneCreate  Tone = "create"
	ToneUpdate  Tone = "update"
	ToneReplace Tone = "replace"
	ToneDelete  Tone = "delete"
	ToneQuiet   Tone = "quiet" // nothing to do, or only read
	ToneDrift   Tone = "drift"
	ToneCost    Tone = "cost"
)

// addressesOf returns the resources that the facts on a node are about, sorted.
func addressesOf(facts []Fact) []string {
	var out []string
	for _, f := range facts {
		out = append(out, f.Address)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// asDict returns v if it is a dict, else nil, which reads as empty.
func asDict(v graph.Value) *graph.Dict {
	d, _ := v.(*graph.Dict)
	return d
}
