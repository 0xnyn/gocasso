package refjson

import (
	"reflect"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/rules/model"
)

// TestFormat has the texts Python's json module escapes, and some it does not.
func TestFormat(t *testing.T) {
	t.Parallel()
	const document = "{\n \"a\": [\n  1,\n  48.0,\n  true,\n  null\n ],\n \"b\": {},\n \"c\": [],\n" +
		" \"d\": \"\\\"\\\\\\n\\r\\t\\b\\f\\u0001 <&> \u00e9 \u2028\"\n}\n"
	n, err := Parse([]byte(document))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(n.Format()); got != document {
		t.Errorf("got  %q\nwant %q", got, document)
	}
}

func TestParseRejects(t *testing.T) {
	t.Parallel()
	for _, document := range []string{``, `{"a":1,"a":2}`, `{} {}`, `[1`} {
		if _, err := Parse([]byte(document)); err == nil {
			t.Errorf("no error for %q", document)
		}
	}
}

// TestDecodeIsStrict checks that nothing in a dump can be lost silently.
func TestDecodeIsStrict(t *testing.T) {
	t.Parallel()
	for document, want := range map[string]string{
		`{"types":["a"],"label":"l","box":"b","new":1}`:            "new has no field",
		`{"types":["a"],"label":"l"}`:                              "box is missing",
		`{"types":["a"],"label":"l","box":"b","link_users":false}`: "would read as absent",
		`{"types":["a"],"label":1,"box":"b"}`:                      "want a string",
		`{"types":"a","label":"l","box":"b"}`:                      "want a dict",
		`[]`:                                                       "want an object",
	} {
		n, err := Parse([]byte(document))
		if err != nil {
			t.Fatal(err)
		}
		err = decodeStruct(n, reflect.ValueOf(&model.SimplifiedSummary{}).Elem(), "")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want an error with %q, got %v", document, want, err)
		}
	}
}
