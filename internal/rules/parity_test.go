package rules_test

import (
	"bytes"
	"io/fs"
	"os"
	"testing"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/refjson"
)

const referenceDir = "../../testdata/rules/reference"

// TestTablesEqualReference is the mechanical check of ID-3: the Go tables,
// written in the dump's format, are the dump, byte for byte. That covers every
// table and entry, their order, and whether an optional value is set.
func TestTablesEqualReference(t *testing.T) {
	t.Parallel()
	for _, name := range rules.Names() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, table := load(t, name)
			got, err := refjson.EncodeProvider(p, table)
			if err != nil {
				t.Fatal(err)
			}
			compare(t, name+".json", got)

			r, i := got.Get("rules"), got.Get("icons")
			constants := r.Get("constants")
			entries := 0
			for _, m := range constants.Members {
				entries += max(1, len(m.Value.Items), len(m.Value.Members))
			}
			steps := 0
			for _, h := range p.Handlers {
				steps += len(h.Transformations)
			}
			t.Logf("equal: %d constants (%d entries), %d handler entries (%d transformations), %d handler functions, "+
				"%d SPECIAL_RESOURCES, %d icons, %d container classes, %d container types, %d+%d draw.io shapes",
				len(constants.Members), entries, len(p.Handlers), steps, len(p.HandlerFunctions),
				len(r.Get("derived").Get("SPECIAL_RESOURCES").Members), len(table.Icons),
				len(i.Get("container_classes").Members), len(table.ContainerTypes),
				len(table.DrawioIconShapes), len(table.DrawioShapeMap))
		})
	}
	t.Run("common", func(t *testing.T) {
		t.Parallel()
		common := rules.Common()
		got, err := refjson.EncodeCommon(common, icons.Common())
		if err != nil {
			t.Fatal(err)
		}
		compare(t, "common.json", got)
		t.Logf("equal: %d transformers, %d renamed types, %d tables from code, %d draw.io tables",
			len(common.Transformers), len(common.RenamedTypes),
			len(got.Get("rules").Get("tables").Members), len(got.Get("icons").Get("drawio").Members))
	})
}

// TestComparisonSeesChanges guards the check itself: small changes to the Go
// tables, including ones of order only, must make it fail.
func TestComparisonSeesChanges(t *testing.T) {
	t.Parallel()
	want := read(t, "aws.json")
	for name, change := range map[string]func(*rules.Provider, *icons.Table){
		"order of a list": func(p *rules.Provider, _ *icons.Table) {
			o := p.Tables.ForcedOrigin
			o[0], o[1] = o[1], o[0]
		},
		"order of a dictionary": func(p *rules.Provider, _ *icons.Table) {
			c := p.Tables.NodeVariants[3].Choices
			c[0], c[1] = c[1], c[0]
		},
		"order of handlers": func(p *rules.Provider, _ *icons.Table) {
			p.Handlers[0], p.Handlers[1] = p.Handlers[1], p.Handlers[0]
		},
		"order of transformations": func(p *rules.Provider, _ *icons.Table) {
			s := p.Handlers[3].Transformations
			s[0], s[1] = s[1], s[0]
		},
		"dropped parameter": func(p *rules.Provider, _ *icons.Table) {
			s := &p.Handlers[0].Transformations[0]
			s.Params = s.Params[1:]
		},
		"empty table made absent": func(p *rules.Provider, _ *icons.Table) {
			p.Tables.SkipSingularExpansion = nil
		},
		"flag": func(p *rules.Provider, _ *icons.Table) {
			p.Tables.SimplifiedSummary[0].LinkUsers = false
		},
		"icon": func(_ *rules.Provider, i *icons.Table) {
			i.Icons[0].Icon += "x"
		},
		"container style": func(_ *rules.Provider, i *icons.Table) {
			i.ContainerClasses[0].Attrs[0].Value = "dotted"
		},
	} {
		p, table := load(t, "aws")
		change(p, table)
		got, err := refjson.EncodeProvider(p, table)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Equal(got.Format(), want) {
			t.Errorf("%s: change not seen", name)
		}
	}
}

func load(t *testing.T, name string) (*rules.Provider, *icons.Table) {
	t.Helper()
	p, err := rules.Lookup(name)
	if err != nil {
		t.Fatal(err)
	}
	table, err := icons.Reference(name)
	if err != nil {
		t.Fatal(err)
	}
	return p, table
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(referenceDir), name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func compare(t *testing.T, name string, got *refjson.Node) {
	t.Helper()
	reportDifference(t, name, got.Format(), read(t, name))
}

// reportDifference fails at the first line that differs.
func reportDifference(t *testing.T, name string, got, want []byte) {
	t.Helper()
	if bytes.Equal(got, want) {
		return
	}
	g, w := bytes.Split(got, []byte("\n")), bytes.Split(want, []byte("\n"))
	for i := range min(len(g), len(w)) {
		if !bytes.Equal(g[i], w[i]) {
			t.Fatalf("%s:%d differs\n got: %s\nwant: %s", name, i+1, g[i], w[i])
		}
	}
	t.Fatalf("%s has %d lines, want %d", name, len(g), len(w))
}
