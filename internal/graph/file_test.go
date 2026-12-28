package graph

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const graphFileFixture = "internal/graph/testdata/graphfiles.json.gz"

// TestGraphFilesMatchPython loads and exports every graph file as the
// reference's graphdata command does, and compares the bytes it would write.
func TestGraphFilesMatchPython(t *testing.T) {
	t.Parallel()
	checkGraphFiles(t, repoRoot)
}

func checkGraphFiles(t *testing.T, root string) {
	t.Helper()
	exported, refused := 0, 0
	for name, want := range decodeFixture(t, root, graphFileFixture).GetDict("files").All() {
		g, err := LoadFile(read(t, filepath.Join(repoRoot, name)))
		var provider Provider
		if err == nil {
			provider, err = ProviderOfGraph(g)
		}
		want := want.(*Dict)
		if failure := want.GetDict("graph"); failure != nil {
			refused++
			kind, _ := failure.GetStr("raises")
			message, _ := failure.GetStr("message")
			switch {
			case err == nil:
				t.Errorf("%s: loads, but the reference fails: %s", name, message)
			case kind == "SystemExit" && err.Error() != message: // its own error, not a crash
				t.Errorf("%s: %q, want %q", name, err, message)
			}
			continue
		}
		if strings.HasSuffix(name, "/string-value.json") {
			// The reference takes the string for a list of characters
			if err == nil {
				t.Errorf("%s loads", name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		exported++
		if text, _ := want.GetStr("graph"); string(ExportJSON(g, provider)) != text {
			t.Errorf("%s: export differs:\n%s\nwant\n%s", name, ExportJSON(g, provider), text)
		}
		if text, _ := want.GetStr("services"); string(ServicesJSON(g)) != text {
			t.Errorf("%s: services differ:\n%s\nwant\n%s", name, ServicesJSON(g), text)
		}
	}
	t.Logf("%d files exported byte for byte, %d refused by both", exported, refused)
	if exported < 59+26+41 {
		t.Errorf("only %d files exported", exported)
	}
}

// Decoding and encoding in the layout a file is written in gives back its
// bytes. Two gallery files are laid out by hand, which no encoder reproduces;
// for them the content and order are compared.
func TestGraphFilesRoundTrip(t *testing.T) {
	t.Parallel()
	layouts := []JSONFormat{{Indent: 2}, {Indent: 4, SortKeys: true}}
	exact, byHand := 0, 0
	files := append(glob(t, "testdata/graphs/*/*.tvg.json", 59+26), glob(t, "testdata/golden/*/*/expected.json", 41)...)
	for _, name := range files {
		data := read(t, name)
		g, err := FromValue(mustDecode(t, data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		found := false
		for _, layout := range layouts {
			found = found || bytes.Equal(EncodeJSON(g.ToValue(), layout), bytes.TrimSuffix(data, []byte("\n")))
		}
		if found {
			exact++
			continue
		}
		byHand++
		strip := strings.NewReplacer(" ", "", "\n", "")
		if strip.Replace(string(EncodeJSON(g.ToValue(), layouts[0]))) != strip.Replace(string(data)) {
			t.Errorf("%s changes when decoded and encoded", name)
		}
	}
	t.Logf("%d files byte-identical, %d identical apart from white space", exact, byHand)
	if byHand != 2 {
		t.Errorf("%d files are not byte-identical, want 2", byHand)
	}
}

func TestLoadFileRefusesDebugDumps(t *testing.T) {
	t.Parallel()
	_, err := LoadFile(read(t, filepath.Join(repoRoot, "testdata/golden/aws/bastion/input.tfdata.json")))
	if !errors.Is(err, ErrDebugDump) {
		t.Errorf("error = %v, want ErrDebugDump", err)
	}
}

// The oracle recorded provider_detection for every golden case.
func TestDetectProvidersMatchesGoldens(t *testing.T) {
	t.Parallel()
	for _, input := range glob(t, "testdata/golden/*/*/input.tfdata.json", 41) {
		got, err := DetectProviders(mustDecode(t, read(t, input)).(*Dict).GetDict("all_resource"))
		if err != nil {
			t.Errorf("%s: %v", input, err)
			continue
		}
		golden, err := filepath.Rel(filepath.Join(repoRoot, "testdata/golden"), filepath.Dir(input))
		if err != nil {
			t.Fatal(err)
		}
		if want := stateAfter(t, golden, 0, "provider_detection"); PyRepr(got) != PyRepr(want) {
			t.Errorf("%s:\n got %s\nwant %s", golden, PyRepr(got), PyRepr(want))
		}
	}
	if _, err := DetectProviders(dict("a.tf", NewList(dict("random_id", dict())))); !errors.Is(err, ErrNoProvider) {
		t.Errorf("error = %v, want ErrNoProvider", err)
	}
}
