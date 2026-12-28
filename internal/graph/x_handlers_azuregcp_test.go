package graph

import (
	"bytes"
	"testing"
)

// The fixture holds texts and what int() of the oracle's Python makes of them;
// tools/fixtures/handlers-azure-gcp records it.
func TestPyInt(t *testing.T) {
	t.Parallel()
	lines := bytes.Split(bytes.TrimSpace(readFixture(t, repoRoot, "internal/graph/testdata/x_handlers_int.jsonl.gz")), []byte("\n"))
	accepted := 0
	for _, line := range lines {
		v, err := DecodeDump(line)
		if err != nil {
			t.Fatal(err)
		}
		c := v.(*Dict)
		text := string(c.GetList("args").Items[0].(Str))
		n, ok := PyInt(text)
		if _, raises := c.GetStr("error"); raises == ok {
			t.Errorf("%.40q: accepted %v", text, ok)
		} else if ok {
			accepted++
			if want := PyStr(c.Get("value")); n.String() != want {
				t.Errorf("%.40q: %s, want %.40s", text, n, want)
			}
		}
	}
	if accepted < 100 || len(lines)-accepted < 100 {
		t.Errorf("%d of %d texts are numbers", accepted, len(lines))
	}
}
