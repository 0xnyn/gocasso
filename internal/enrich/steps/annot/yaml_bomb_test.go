package annot

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
)

// bomb is a text of a few hundred bytes whose aliases stand for 9^levels
// values. link writes the reference to the level before.
func bomb(levels int, first string, link func(previous string) string) string {
	var b strings.Builder
	b.WriteString("format: 0.3\na: &a " + first + "\n")
	for i := 1; i < levels; i++ {
		fmt.Fprintf(&b, "%c: &%[1]c %s\n", 'a'+i, link(string(rune('a'+i-1))))
	}
	return b.String()
}

func nineTimes(item string) string { return "[" + strings.Repeat(item+",", 8) + item + "]" }

// cheaply runs f, which must not take long or much memory.
func cheaply(t *testing.T, f func()) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	f()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; took > time.Second || used > 20<<20 {
		t.Errorf("took %v and allocated %d bytes", took, used)
	}
}

func TestYAMLBombs(t *testing.T) {
	for name, text := range map[string]string{
		"lists": bomb(9, nineTimes(`"x"`), func(p string) string { return nineTimes("*" + p) }),
		"mappings": bomb(9, "{k: x}", func(p string) string {
			return fmt.Sprintf("{p: *%s, q: *%[1]s, r: *%[1]s, s: *%[1]s, t: *%[1]s, u: *%[1]s, v: *%[1]s, w: *%[1]s, x: *%[1]s}", p)
		}),
		"merge keys":     bomb(9, "{k: x}", func(p string) string { return "{<<: " + nineTimes("*"+p) + "}" }),
		"single pairs":   bomb(9, nineTimes(`"x"`), func(p string) string { return nineTimes("k: *" + p) }),
		"under a budget": bomb(3, nineTimes(`"x"`), func(p string) string { return nineTimes("*" + p) }) + "many: [" + strings.Repeat("*c,", 100) + "]",
		"deep": "a0: &a0 [x]\n" + func() string {
			var b strings.Builder
			for i := range 300 {
				fmt.Fprintf(&b, "a%d: &a%[1]d [*a%[2]d]\n", i+1, i)
			}
			return b.String()
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			cheaply(t, func() {
				_, err := DecodeYAML([]byte(text))
				var y *YAMLError
				if !errors.As(err, &y) || !y.Unsupported || !strings.Contains(err.Error(), "aliases") {
					t.Errorf("error %v", err)
				}
			})
			// The annotation file of a graph file, which copied the value first.
			path := filepath.Join(t.TempDir(), "bomb.yml")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			cheaply(t, func() {
				_, err := LoadGraphAnnotations(path, graph.NewGraph(), DecodeYAML, nil)
				if err == nil || !strings.Contains(err.Error(), "aliases") || !strings.Contains(err.Error(), path) {
					t.Errorf("error %v", err)
				}
			})
		})
	}
}

// What people use anchors for still works, and so does a long file without any.
func TestYAMLAnchors(t *testing.T) {
	v, err := DecodeYAML([]byte(`
base: &base {color: red, steps: [a, b]}
one: {<<: *base, color: blue}
two: {<<: [*base, {extra: 1}]}
all: [*base, *base]
`))
	want := "{'base': {'color': 'red', 'steps': ['a', 'b']}, 'one': {'color': 'blue', 'steps': ['a', 'b']}, " +
		"'two': {'extra': 1, 'color': 'red', 'steps': ['a', 'b']}, 'all': [{'color': 'red', 'steps': ['a', 'b']}, {'color': 'red', 'steps': ['a', 'b']}]}"
	if err != nil || graph.PyRepr(v) != want {
		t.Errorf("got %s, %v", graph.PyRepr(v), err)
	}
	long := "a: &a [x, y]\nb:\n" + strings.Repeat("- z\n", maxAliasNodes+10) + strings.Repeat("- *a\n", maxAliasNodes/3-10)
	if _, err := DecodeYAML([]byte(long)); err != nil {
		t.Errorf("a long file: %v", err)
	}
}
