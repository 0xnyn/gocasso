package pyhcl2

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

// TestRecorded compares with python-hcl2 8.2.0 on the recorded corpus: the HCL
// files at hand, every form of expression in several places, and random and
// damaged texts. tools/fixtures/source/corpus.py makes it.
func TestRecorded(t *testing.T) {
	for _, name := range []string{"files", "snippets", "random"} {
		t.Run(name, func(t *testing.T) {
			f, err := os.Open(filepath.Join( //nolint:gosec // G304: one of the names above
				"..", "..", "..", "..", "testdata", "hcl", name+".jsonl.gz"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			z, err := gzip.NewReader(f)
			if err != nil {
				t.Fatal(err)
			}
			compare(t, z)
		})
	}
}

// compare checks every line of a corpus, including the order of keys.
func compare(t *testing.T, corpus io.Reader) {
	t.Helper()
	lines := bufio.NewReader(corpus)
	total, rejected, wrong := 0, 0, 0
	for {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		v, err := graph.DecodeJSON(line)
		if err != nil {
			t.Fatal(err)
		}
		c := v.(*graph.Dict)
		name, _ := c.GetStr("name")
		text, _ := c.GetStr("in")
		total++
		got, err := Parse(text)
		want, accepted := c.Lookup("out")
		if !accepted {
			rejected++
		}
		problem := ""
		switch {
		case accepted && err != nil:
			problem = "rejected: " + err.Error()
		case !accepted && err == nil:
			problem = "accepted, but python-hcl2 says " + graph.PyStr(c.Get("error")) + "\n got " + encode(got)
		case accepted && encode(got) != encode(want):
			problem = "differs\n got " + encode(got) + "\nwant " + encode(want)
		}
		if problem == "" {
			continue
		}
		if wrong++; wrong <= 15 {
			t.Errorf("%s: %s\n  in %.600q", name, problem, text)
		}
	}
	t.Logf("%d of %d match, %d of them rejected by both", total-wrong, total, rejected)
	if wrong > 0 || total == 0 {
		t.Errorf("%d of %d differ", wrong, total)
	}
}

func encode(v graph.Value) string {
	return string(bytes.TrimSpace(graph.EncodeJSON(v, graph.JSONFormat{Unicode: true})))
}

func TestSyntaxErrorSaysWhere(t *testing.T) {
	_, err := Parse("a = 1\nbé = = 2\n")
	if err == nil || !strings.HasPrefix(err.Error(), "line 2, column 2: unexpected") {
		t.Errorf("got %v", err)
	}
	_, err = Parse("a {\n")
	if err == nil || !strings.Contains(err.Error(), "end of file") {
		t.Errorf("got %v", err)
	}
}
