package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNoJoinedArithmetic builds the program for arm64, on whatever this runs,
// and looks for instructions that join x*y + z into one that rounds once. amd64
// has none, so a picture could differ between the two in the last digit, and
// with that in the choice between two layouts. float64(x*y) + z prevents it. The
// line that is named is that of the sum; the product can be where it is called.
func TestNoJoinedArithmetic(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and disassembles the program")
	}
	program := filepath.Join(t.TempDir(), "gocasso")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", program, ".") //nolint:gosec // this test
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// What is laid out and drawn, and the numbers that go into a graph.
	list := exec.Command("go", "tool", "objdump", "-s", `gocasso/internal/(annotate|build|engine|enrich|graph|layout|overlay|render|scene|style)[./]`, program) //nolint:gosec // this test
	var stderr bytes.Buffer
	list.Stderr = &stderr
	out, err := list.Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	joined := regexp.MustCompile(`\bFN?M(ADD|SUB)[SD]\b`)
	functions, function := 0, ""
	lines := bufio.NewScanner(bytes.NewReader(out))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line := lines.Text()
		if name, ok := strings.CutPrefix(line, "TEXT "); ok {
			function, _, _ = strings.Cut(name, "(SB)")
			functions++
		} else if joined.MatchString(line) {
			t.Errorf("%s: %s joins a product and a sum; write float64(x*y) + z", function, strings.Fields(line)[0])
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	if functions < 1000 {
		t.Errorf("only %d functions were looked at", functions)
	}
}
