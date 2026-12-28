package drawio_test

import (
	"bytes"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/render/drawio"
)

// other is a project that has only the users and the internet, and if shared is
// set the network, in common with project.
func other(shared bool) graphFile {
	g := graphFile{
		"tv_aws_internet.gateway": {"aws_lambda_function.f0"},
	}
	for i := range 11 {
		name := "aws_lambda_function.f" + string(rune('0'+i%10)) + strings.Repeat("x", i/10)
		g[name] = []string{"aws_dynamodb_table.t"}
	}
	g["aws_dynamodb_table.t"] = []string{}
	if shared {
		g["aws_vpc.main"] = []string{"aws_lambda_function.f1"}
	}
	return g
}

func TestMergeRefusesAnotherProject(t *testing.T) {
	t.Parallel()
	from := func(source string) drawio.Origin { return drawio.Origin{Source: source} }
	stamped := func(g graphFile, source string) []byte {
		data, err := drawio.Stamp(export(t, g, 0), from(source))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	big := other(true).with(func(g graphFile) { // eleven more, so that one shared name is less than a tenth
		for _, n := range "abcdefghijk" {
			g["aws_sqs_queue."+string(n)] = []string{"aws_dynamodb_table.t"}
		}
	})
	bigToo := graphFile{"aws_vpc.main": {"aws_instance.a"}, "aws_instance.a": {}}
	for _, n := range "bcdefghijklm" {
		bigToo["aws_instance."+string(n)] = []string{"aws_instance.a"}
	}
	for _, c := range []struct {
		name           string
		existing       []byte
		next           graphFile
		source         string
		refused        bool
		matched, inOld int
	}{
		{"nothing in common", stamped(project(), "shop"), other(false), "shop", true, 0, 8},
		{"nothing in common, without data", export(t, project(), 0), other(false), "", true, 0, 8},
		{"one name in common, another source", stamped(big, "a"), bigToo, "b", true, 1, 24},
		{"one name in common, the same source", stamped(big, "a"), bigToo, "a", false, 0, 0},
		{"one name in common, unknown source", stamped(big, ""), bigToo, "b", false, 0, 0},
		{"renamed source", stamped(project(), "a"), project(), "b", false, 0, 0},
		{"grown a lot, another source", stamped(graphFile{"aws_dynamodb_table.t": {}}, "a"), big, "b", false, 0, 0},
		{"into a module, another source", stamped(project(), "a"), project().inModule(`module.x["a.b"].`), "b", false, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fresh := export(t, c.next, 0)
			_, _, err := drawio.Merge(c.existing, fresh, drawio.MergeOptions{Origin: from(c.source)})
			var foreign *drawio.ForeignError
			if errors.As(err, &foreign) != c.refused || !c.refused && err != nil {
				t.Fatalf("error %v, want refused: %v", err, c.refused)
			}
			if !c.refused {
				return
			}
			if foreign.Matched != c.matched || foreign.Old != c.inOld {
				t.Errorf("%+v", foreign)
			}
			if _, _, err := drawio.Merge(c.existing, fresh, drawio.MergeOptions{Origin: from(c.source), Force: true}); err != nil {
				t.Errorf("with Force: %v", err)
			}
		})
	}
}

func TestNotADrawIOFile(t *testing.T) {
	t.Parallel()
	for start, what := range map[string]string{
		"\x89PNG\r\n\x1a\n\x00\x00": "PNG", "\xff\xd8\xff\xe0": "JPEG", "%PDF-1.7": "PDF", "PK\x03\x04": "ZIP",
		"<svg content=\"&lt;mxfile/&gt;\"/>": "SVG",
		"\xef\xbb\xbf<?xml version='1.0'?>\n<!-- <mxfile> --><!DOCTYPE svg PUBLIC 'x' 'y'>\n<svg:svg/>": "SVG",
		"<!DOCTYPE html>\n<HTML><br>": "HTML",
	} {
		_, err := drawio.Inspect([]byte(start))
		var other *drawio.NotXMLError
		if !errors.As(err, &other) || !strings.Contains(err.Error(), what) || !strings.Contains(err.Error(), "Export as > XML") {
			t.Errorf("%q: %v", start, err)
		}
		if !errors.Is(err, drawio.ErrNotOurs) {
			t.Errorf("%q: not ErrNotOurs", start)
		}
	}
	for _, text := range []string{"", "<", "<!--", "<?xml", "plain text", "<mxfile"} {
		var other *drawio.NotXMLError
		if _, err := drawio.Inspect([]byte(text)); err == nil || errors.As(err, &other) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// The settings are in the file, survive draw.io's compression, and a change of them
// alone changes nothing else.
func TestSettingsStay(t *testing.T) {
	t.Parallel()
	export := export(t, project(), 0)
	was := drawio.Origin{Settings: map[string]string{"title": "A & \"B\"\n<c>"}, Source: "s"}
	first, err := drawio.Stamp(export, was)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{first, pack(t, first)} {
		x, err := drawio.Inspect(data)
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(x.Settings, was.Settings) || x.Source != "s" || x.Timestamp != "2023-11-14 22:13:20 UTC" {
			t.Errorf("%+v", x)
		}
	}
	if _, r := merge(t, first, export, drawio.MergeOptions{Origin: was}); r.Changed {
		t.Error("the same settings change the file")
	}
	second, r := merge(t, first, export, drawio.MergeOptions{Origin: drawio.Origin{Settings: map[string]string{"detail": "services"}, Source: "s"}})
	if !r.Changed || !bytes.Equal(snapshotData.ReplaceAll(first, nil), snapshotData.ReplaceAll(second, nil)) {
		t.Error("the settings are not all that changed")
	}
	if x, _ := drawio.Inspect(second); x.Settings["detail"] != "services" || len(x.Settings) != 1 {
		t.Errorf("%+v", x)
	}
	// Files from before there were settings.
	if x, err := drawio.Inspect(stamp(t, export)); err != nil || x.Settings != nil || x.Timestamp == "" {
		t.Errorf("%+v, %v", x, err)
	}
	if x, err := drawio.Inspect(export); err != nil || x.Timestamp != "" {
		t.Errorf("%+v, %v", x, err)
	}
}
