package overlaytest_test

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// hiddenInGolden is how many texts in the attributes of the golden cases the standard
// mode hides, or hides a part of. Each was looked at. If the number changes, look
// at what is new: with GOCASSO_WRITE_HIDDEN=file the test writes them all.
const hiddenInGolden = 746

// Ordinary configurations stay readable: a rule that takes more than secrets is
// seen here.
func TestOrdinaryValuesStay(t *testing.T) {
	t.Parallel()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	var hidden []string
	texts := 0
	for _, c := range cases {
		st := enriched(t, c, enrich.DefaultCorrections())
		r := overlay.NewRedactor(st, false)
		marks := overlay.PlanMarks(st)
		compare := func(where string, before, after graph.Value) {
			changed(where, before, after, func(path, text, now string) {
				texts++
				if text != now {
					hidden = append(hidden, c.Name+"\t"+path+"\t"+strconv.Quote(text)+"\t"+strconv.Quote(now))
				}
			})
		}
		for node := range st.OriginalMeta.All() {
			attrs := st.OriginalMeta.GetDict(node)
			compare("plan "+node, attrs, r.Attributes(attrs, marks[overlay.Address(node)].Sensitive))
		}
		for node := range st.Meta.All() {
			attrs := st.Meta.GetDict(node)
			compare("graph "+node, attrs, r.Loose(attrs, marks[overlay.Address(node)].Sensitive))
		}
		dump, err := c.Dump()
		if err != nil {
			t.Fatal(err)
		}
		replayed, err := enrich.FromReplay(dump)
		if err != nil {
			t.Fatal(err)
		}
		compare("dump", dump, overlay.NewDumpRedactor(replayed).Redact(dump))
	}
	slices.Sort(hidden)
	if file := os.Getenv("GOCASSO_WRITE_HIDDEN"); file != "" {
		if err := os.WriteFile(file, []byte(strings.Join(hidden, "\n")+"\n"), 0o600); err != nil { //nolint:gosec // G703: whoever runs the test names it
			t.Fatal(err)
		}
	}
	t.Logf("%d of %d texts are hidden, or a part of them", len(hidden), texts)
	if len(hidden) != hiddenInGolden {
		t.Errorf("%d texts are hidden, and not %d", len(hidden), hiddenInGolden)
	}
}

// changed calls visit for every text in a value, with what became of it. A key
// counts as a text, too.
func changed(path string, before, after graph.Value, visit func(path, before, after string)) {
	switch b := before.(type) {
	case *graph.Dict:
		if a, ok := after.(*graph.Dict); ok {
			keys := a.Keys()
			for i, key := range b.Keys() {
				visit(path+" key", key, keys[i])
				changed(path+"."+key, b.Get(key), a.Get(keys[i]), visit)
			}
			return
		}
		visit(path, graph.PyRepr(b), graph.PyRepr(after))
	case *graph.List:
		if a, ok := after.(*graph.List); ok && len(a.Items) == len(b.Items) {
			for i := range b.Items {
				changed(path+"["+strconv.Itoa(i)+"]", b.Items[i], a.Items[i], visit)
			}
			return
		}
		visit(path, graph.PyRepr(b), graph.PyRepr(after))
	case graph.Str:
		now := redact.Placeholder
		if a, ok := after.(graph.Str); ok {
			now = string(a)
		}
		visit(path, string(b), now)
	}
}
