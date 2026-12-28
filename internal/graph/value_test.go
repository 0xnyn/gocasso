package graph

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"unicode/utf8"
)

const reprCorpus = "internal/graph/testdata/repr.jsonl.gz"

// TestPyRepr compares with what Python printed for a few thousand random
// values. Each line is [value, repr(value), str(value), json.dumps(value)].
func TestPyRepr(t *testing.T) {
	t.Parallel()
	checkReprs(t, readFixture(t, repoRoot, reprCorpus), 3000)
}

func checkReprs(t *testing.T, corpus []byte, atLeast int) {
	t.Helper()
	n := 0
	lines := bufio.NewScanner(bytes.NewReader(corpus))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		n++
		l := mustDecode(t, lines.Bytes()).(*List)
		v := l.Items[0]
		for i, got := range []string{PyRepr(v), PyStr(v), string(EncodeJSON(v, JSONFormat{}))} {
			if want := string(l.Items[i+1].(Str)); got != want {
				t.Errorf("line %d: %s:\n got %s\nwant %s", n, []string{"repr", "str", "json"}[i], got, want)
			}
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	if n < atLeast {
		t.Errorf("only %d values in the corpus", n)
	}
}

func TestPyReprOfSets(t *testing.T) {
	t.Parallel()
	for want, v := range map[string]Value{
		"set()":         NewSet(),
		"{'b', 'a'}":    NewSet(Str("b"), Str("a"), Str("b")),
		"[None, {'x'}]": NewList(nil, NewSet(Str("x"))),
		"[inf, -inf]":   NewList(Float(math.Inf(1)), Float(math.Inf(-1))),
		"{'n': nan}":    dict("n", Float(math.NaN())),
	} {
		if PyRepr(v) != want {
			t.Errorf("PyRepr = %s, want %s", PyRepr(v), want)
		}
	}
}

func dict(pairs ...any) *Dict {
	d := &Dict{}
	for i := 0; i < len(pairs); i += 2 {
		pair := pairs[i : i+2]
		v, _ := pair[1].(Value) // an untyped nil is None
		d.Set(pair[0].(string), v)
	}
	return d
}

func TestPyEqualAndTruthy(t *testing.T) {
	t.Parallel()
	two53 := &BigInt{}
	two53.SetString("9007199254740993", 10)
	equal := [][2]Value{
		{Bool(true), Int(1)},
		{Int(1), Float(1)},
		{Float(0), Bool(false)},
		{Int(9007199254740993), two53},
		{Float(math.Inf(1)), Float(math.Inf(1))},
		{dict("a", Int(1), "b", nil), dict("b", nil, "a", Bool(true))},
		{NewSet(Str("a"), Str("b")), NewSet(Str("b"), Str("a"))},
	}
	for _, p := range equal {
		if !PyEqual(p[0], p[1]) || !PyEqual(p[1], p[0]) {
			t.Errorf("%s != %s", PyRepr(p[0]), PyRepr(p[1]))
		}
	}
	different := [][2]Value{
		{nil, Bool(false)},
		{Str("1"), Int(1)},
		{Int(9007199254740993), Float(9007199254740992)},
		{Float(math.NaN()), Float(math.NaN())},
		{NewList(), dict()},
		{NewStrList("a", "b"), NewStrList("b", "a")},
		{dict("a", nil), dict("b", nil)},
		{Float(math.Inf(1)), Int(1)},
	}
	for _, p := range different {
		if PyEqual(p[0], p[1]) || PyEqual(p[1], p[0]) {
			t.Errorf("%s == %s", PyRepr(p[0]), PyRepr(p[1]))
		}
	}
	for _, v := range []Value{nil, Bool(false), Int(0), Float(0), Str(""), NewList(), dict(), NewSet(), &BigInt{}} {
		if Truthy(v) {
			t.Errorf("%s is truthy", PyRepr(v))
		}
	}
	for _, v := range []Value{Bool(true), Int(-1), Float(0.1), Str("0"), NewList(nil), dict("", nil), NewSet(nil), two53} {
		if !Truthy(v) {
			t.Errorf("%s is falsy", PyRepr(v))
		}
	}
}

func TestDeepCopySharesNothing(t *testing.T) {
	t.Parallel()
	inner := NewList(Int(1))
	d := dict("l", inner, "s", NewSet(inner), "d", dict("x", inner))
	c := DeepCopy(d)
	before := PyRepr(c)
	inner.Append(Int(2))
	if PyRepr(c) != before || PyRepr(d) == before {
		t.Errorf("copy = %s, original = %s", PyRepr(c), PyRepr(d))
	}
}

// Every step file is written by Python with indent 1 and as an input file with
// indent 4, so decoding and encoding must give back the same bytes.
func TestJSONReproducesDumps(t *testing.T) {
	t.Parallel()
	files := map[string]JSONFormat{}
	for _, f := range glob(t, "testdata/golden/*/*/steps/*.json", 41*20) {
		files[f] = JSONFormat{Indent: 1, Unicode: true}
	}
	for _, f := range glob(t, "testdata/golden/*/*/oracle-final.json", 41) {
		files[f] = JSONFormat{Indent: 4, SortKeys: true}
	}
	for name, format := range files {
		data := read(t, name)
		v, err := DecodeDump(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := EncodeJSON(v, format); !bytes.Equal(bytes.TrimSuffix(data, []byte("\n")), got) {
			t.Errorf("%s changes when decoded and encoded", name)
		}
	}
}

func TestDecodeJSONErrors(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"", "{", "[1,]", "[1 2]", `{"a" 1}`, `{1: 2}`, "[] []", "nul", "NaN", "[Infinity]", "'a'",
		"\ufeff{}", "\"\xff\"", "\"a\nb\"", "01",
	} {
		if v, err := DecodeJSON([]byte(in)); err == nil {
			t.Errorf("%q decodes to %s", in, PyRepr(v))
		}
	}
}

func TestDecodeJSONLikePython(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`{"b":1,"a":2,"b":3}`:      "{'b': 3, 'a': 2}",
		`[1, 1.0, 1e2, -0, -0.0]`:  "[1, 1.0, 100.0, 0, -0.0]",
		`[1e999, 1e-999]`:          "[inf, 0.0]",
		`9223372036854775808`:      "9223372036854775808",
		`{"$set": ["b", "a"]}`:     "{'$set': ['b', 'a']}",
		`"\ud83d\ude00 \u00e9 \/"`: "'😀 é /'",
	} {
		if got := PyRepr(mustDecode(t, []byte(in))); got != want {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
}

func FuzzDecodeJSON(f *testing.F) {
	for _, s := range []string{`{"a":[1,2.5,"x\u0000",null,true]}`, `[[],{}]`, `{"$set":["a"]}`, `1e400`, `{"a":1,"a":2}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := DecodeJSON(data)
		if err == nil != (json.Valid(data) && utf8.Valid(data)) {
			t.Fatalf("error = %v, but encoding/json disagrees", err)
		}
		if err != nil || bytes.ContainsAny(data, "eE") { // infinity cannot be read back
			return
		}
		once := EncodeJSON(v, JSONFormat{Indent: 2})
		if twice := EncodeJSON(mustDecode(t, once), JSONFormat{Indent: 2}); !bytes.Equal(once, twice) {
			t.Errorf("%s\nbecomes\n%s", once, twice)
		}
	})
}
