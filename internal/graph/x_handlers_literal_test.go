package graph

import (
	"bytes"
	"math"
	"testing"
)

// The fixture holds texts and what ast.literal_eval of the oracle's Python makes
// of them, one a line: {"args": [text], "value": ..., "tuple": ...} or
// {"args": [text], "error": ...}.
func TestLiteralEval(t *testing.T) {
	t.Parallel()
	lines := bytes.Split(bytes.TrimSpace(readFixture(t, repoRoot, "internal/graph/testdata/x_handlers_literal.jsonl.gz")), []byte("\n"))
	if len(lines) < 1500 {
		t.Fatalf("only %d cases", len(lines))
	}
	accepted := 0
	for _, line := range lines {
		v, err := DecodeDump(line)
		if err != nil {
			t.Fatal(err)
		}
		c := v.(*Dict)
		text := string(c.GetList("args").Items[0].(Str))
		got, isTuple, err := LiteralEval(text)
		if want, raises := c.GetStr("error"); raises || err != nil {
			if raises != (err != nil) {
				t.Errorf("%q: error %v, want %q", text, err, want)
			}
			continue
		}
		accepted++
		layout := JSONFormat{Compact: true}
		g, w := EncodeJSON(got, layout), EncodeJSON(c.Get("value"), layout)
		if !bytes.Equal(g, w) || Bool(isTuple) != c.Get("tuple") {
			t.Errorf("%q: %s (tuple %v), want %s (tuple %v)", text, g, isTuple, w, c.Get("tuple"))
		}
	}
	if accepted < 200 {
		t.Errorf("only %d cases are literals", accepted)
	}
	// JSON has no infinity, so the fixture cannot hold this
	if got, _, err := LiteralEval("-1e999"); err != nil || got != Float(math.Inf(-1)) {
		t.Errorf("-1e999: %v, %v", got, err)
	}
}
