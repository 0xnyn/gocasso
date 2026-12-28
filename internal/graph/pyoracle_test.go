//go:build pyoracle

package graph

import (
	"bytes"
	"compress/gzip"
	"math"
	"math/big"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"unicode"
)

// These tests ask the reference itself instead of trusting the recorded
// fixtures. They need uv and the checkout in reference/:
//
//	go test -tags pyoracle ./internal/graph ./internal/validate
//
// GOCASSO_RECORD=1 also rewrites the corpus of TestPyRepr.

func pyref(t *testing.T, stdin []byte, args ...string) []byte {
	t.Helper()
	//nolint:gosec // G204: the arguments are the test's own
	cmd := exec.CommandContext(t.Context(), filepath.Join(repoRoot, "tools/parity/pyref"), args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("pyref %v: %v\n%s", args, err, &stderr)
	}
	return out
}

func TestLivePyRepr(t *testing.T) {
	seed := rand.Uint64() //nolint:gosec // G404: test data
	if os.Getenv("GOCASSO_RECORD") != "" {
		seed = 1
	}
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // G404: test data
	var values, corpus bytes.Buffer
	var lines [][]byte
	for range 4000 {
		line := EncodeJSON(randomValue(r, 3), JSONFormat{Compact: true})
		lines = append(lines, line)
		values.Write(append(line, '\n'))
	}
	answers := bytes.Split(bytes.TrimSpace(pyref(t, values.Bytes(), "repr")), []byte("\n"))
	if len(answers) != len(lines) {
		t.Fatalf("%d answers for %d values", len(answers), len(lines))
	}
	for i, answer := range answers {
		corpus.WriteByte('[')
		corpus.Write(lines[i])
		corpus.WriteByte(',')
		corpus.Write(answer[1:])
		corpus.WriteByte('\n')
	}
	checkReprs(t, corpus.Bytes(), 4000)
	if os.Getenv("GOCASSO_RECORD") != "" && !t.Failed() {
		var packed bytes.Buffer
		w := gzip.NewWriter(&packed)
		if _, err := w.Write(corpus.Bytes()); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repoRoot, reprCorpus), packed.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestLiveCharacterClasses compares the classes with Python's for every
// character. Printable must agree exactly, since it decides what PyRepr writes.
// The others may differ on characters that only Go's Unicode version has.
func TestLiveCharacterClasses(t *testing.T) {
	answer := mustDecode(t, pyref(t, nil, "unicode")).(*Dict)
	version, _ := answer.GetStr("version")
	t.Logf("Unicode %s in Python, %s in Go", version, unicode.Version)
	classes := answer.GetDict("classes")
	class := func(pattern string) func(rune) bool {
		re := regexp.MustCompile(pattern)
		return func(r rune) bool { return re.MatchString(string(r)) }
	}
	tests := map[string]func(r rune) bool{
		"printable": pyPrintable,
		"space":     pySpaceRune,
		"strip":     pySpaceRune,
		"alpha":     unicode.IsLetter,
		`\w`:        class(pyWord),
		`\d`:        class(pyDigit),
		`\s`:        class(pySpace),
	}
	for name, test := range tests {
		python := make([]bool, unicode.MaxRune+1)
		for _, span := range classes.GetList(name).Items {
			ends := span.(*List).Items
			for r := ends[0].(Int); r <= ends[1].(Int); r++ {
				python[r] = true
			}
		}
		n := 0
		var first rune
		for r := range rune(unicode.MaxRune + 1) {
			newer := name != "printable" && unicode.Is(unicode17, r)
			if (r < 0xd800 || r > 0xdfff) && !newer && test(r) != python[r] {
				if n++; n == 1 {
					first = r
				}
			}
		}
		if n > 0 {
			t.Errorf("%s: %d characters differ, first %U (Go: %v)", name, n, first, test(first))
		}
	}
}

func TestLiveHelpers(t *testing.T) {
	dir := t.TempDir()
	pyref(t, nil, "names", "-o", dir)
	checkHelpers(t, dir)
	sameFixture(t, dir, helperFixture)
}

func TestLiveGraphFiles(t *testing.T) {
	dir := t.TempDir()
	pyref(t, nil, "graphfiles", "-o", dir)
	checkGraphFiles(t, dir)
	sameFixture(t, dir, graphFileFixture)
}

func TestLiveTables(t *testing.T) {
	dir := t.TempDir()
	pyref(t, nil, "tables", "-o", dir)
	for _, name := range []string{
		"internal/graph/tables_gen.go", "internal/validate/tables_gen.go", "internal/validate/node_types.txt",
	} {
		if !bytes.Equal(read(t, filepath.Join(dir, name)), read(t, filepath.Join(repoRoot, name))) {
			t.Errorf("%s is stale: run tools/parity/pyref tables", name)
		}
	}
}

func sameFixture(t *testing.T, dir, name string) {
	t.Helper()
	if !bytes.Equal(readFixture(t, dir, name), readFixture(t, repoRoot, name)) {
		t.Errorf("%s is stale: run tools/parity/pyref", name)
	}
}

// randomValue makes nested values that lean towards what is hard to print:
// quotes, escapes, unprintable characters, and floats near the switch to
// exponents.
func randomValue(r *rand.Rand, depth int) Value {
	kind := r.IntN(10)
	if depth == 0 {
		kind = r.IntN(7)
	}
	switch kind {
	case 0:
		return []Value{nil, Bool(true), Bool(false)}[r.IntN(3)]
	case 1:
		return Int(r.Uint64() >> r.IntN(64)) //nolint:gosec // any bits will do
	case 2:
		b := &BigInt{}
		b.Lsh(big.NewInt(r.Int64()|1<<62), uint(1+r.IntN(80)))
		if r.IntN(2) == 0 {
			b.Neg(&b.Int)
		}
		return b
	case 3:
		return Float(randomFloat(r))
	case 7, 8:
		d := &Dict{}
		for range r.IntN(5) {
			d.Set(randomString(r), randomValue(r, depth-1))
		}
		return d
	case 9:
		l := NewList()
		for range r.IntN(5) {
			l.Append(randomValue(r, depth-1))
		}
		return l
	default:
		return Str(randomString(r))
	}
}

func randomFloat(r *rand.Rand) float64 {
	switch r.IntN(4) {
	case 0: // any finite bit pattern
		for {
			if f := math.Float64frombits(r.Uint64()); !math.IsNaN(f) && !math.IsInf(f, 0) {
				return f
			}
		}
	case 1:
		return float64(r.IntN(2000)-1000) / 8
	case 2:
		return math.Pow(10, float64(r.IntN(44)-22))
	default:
		return (r.Float64() - 0.5) * math.Pow(10, float64(r.IntN(24)-6))
	}
}

func randomString(r *rand.Rand) string {
	pieces := []string{
		"'", `"`, `\`, "\n", "\r", "\t", "\x00", "\x1b", "\x7f", "\u0085", "\u00a0", "\u00ad",
		"é", "中", "\u200b", "\u2028", "\ue000", "😀", "\U000e0001", "${var.x}", "aws_vpc.main[0].id", " ",
	}
	s := ""
	for range r.IntN(6) {
		switch r.IntN(4) {
		case 0:
			s += pieces[r.IntN(len(pieces))]
		case 1:
			// Any assigned or unassigned character but a surrogate
			if c := r.Int32N(0x30000); c < 0xd800 || c > 0xdfff {
				s += string(c)
			}
		default:
			s += string('a' + r.Int32N(26))
		}
	}
	return s
}
