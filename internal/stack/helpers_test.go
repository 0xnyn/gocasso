package stack_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/stack"
)

const fixtures = "../../testdata/stack"

// table writes the connections of a stack, one a line, as in expected.txt.
func table(r stack.Resolution) string {
	var b strings.Builder
	for _, c := range r.Connections {
		b.WriteString(c.String())
		switch {
		case c.Precision == stack.ResourceToUnit:
			fmt.Fprintf(&b, " [%s: %s]", c.Precision, c.Reason)
		case c.Precision == stack.UnitToUnit:
			fmt.Fprintf(&b, " [%s]", c.Precision)
		case len(c.Chain) > 1:
			var via []string
			for _, w := range c.Chain {
				via = append(via, string(w.From)+"."+w.Output)
			}
			fmt.Fprintf(&b, " [via %s]", strings.Join(via, ", "))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// expected reads the table of a fixture, which was written by hand from its
// code.
func expected(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures, name, "expected.txt")) //nolint:gosec // a fixture
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
