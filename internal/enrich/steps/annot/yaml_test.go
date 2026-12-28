package annot

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

// readCases reads a recording: a JSON object per line, gzipped or not.
func readCases(t *testing.T, name string) []*graph.Dict {
	t.Helper()
	data, err := os.ReadFile(name) //nolint:gosec // G304: a test's own file
	if err != nil {
		t.Fatal(err)
	}
	var r io.Reader = bytes.NewReader(data)
	if strings.HasSuffix(name, ".gz") {
		if r, err = gzip.NewReader(r); err != nil {
			t.Fatal(err)
		}
	}
	var cases []*graph.Dict
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, 1<<24)
	for lines.Scan() {
		v, err := graph.DecodeJSON(lines.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, v.(*graph.Dict))
	}
	if err := lines.Err(); err != nil || len(cases) == 0 {
		t.Fatalf("%s: %d cases, %v", name, len(cases), err)
	}
	return cases
}

// recording returns the committed recording of a test, or the one named by an
// environment variable, for longer runs with a new one.
func recording(committed, variable string) string {
	if name := os.Getenv(variable); name != "" {
		return name
	}
	return committed
}

// TestDecodeYAML compares with PyYAML's safe_load on every YAML file of the
// reference (its annotation files, and others), a list of tricky texts, and
// random variations of them: equal values, by repr, or equal error messages.
func TestDecodeYAML(t *testing.T) {
	badBytes := regexp.MustCompile(`'utf-8' codec can't decode bytes? .*`)
	counts := map[string]int{}
	for _, c := range readCases(t, recording("testdata/yaml.jsonl.gz", "GOCASSO_ANNOT_YAML")) {
		src, _ := c.GetStr("src")
		v, err := DecodeYAML([]byte(src))
		var y *YAMLError
		errors.As(err, &y)
		if want, ok := c.GetStr("repr"); ok {
			counts["value"]++
			if y != nil && y.Unsupported {
				// The unsupported value was replaced by a later equal key.
				counts["value, but unsupported here"]++
			} else if err != nil || graph.PyRepr(v) != want {
				t.Errorf("%q:\n got %s, %v\nwant %s", src, graph.PyRepr(v), err, want)
			}
		} else if want, ok := c.GetStr("err"); ok {
			counts["error"]++
			// The one message that is not the same: Python's names the byte.
			want = badBytes.ReplaceAllString(want, "the escaped bytes are not valid UTF-8")
			if y == nil || !y.Unsupported && y.Text("<file>") != want {
				t.Errorf("%q:\n got %s, %v\nwant error %s", src, graph.PyRepr(v), err, want)
			} else if y.Unsupported {
				counts["error, but unsupported here"]++
			}
		} else if c.Has("crash") {
			counts["crash"]++
			if err == nil {
				t.Errorf("%q: got %s, want an error", src, graph.PyRepr(v))
			}
		} else {
			counts["unsupported"]++
			if y == nil || !y.Unsupported {
				t.Errorf("%q: got %s, %v; want an unsupported error", src, graph.PyRepr(v), err)
			}
		}
	}
	t.Log(counts)
	if lost := counts["value, but unsupported here"]; lost*50 > counts["value"] {
		t.Errorf("%d of %d good texts are unsupported", lost, counts["value"])
	}
}
