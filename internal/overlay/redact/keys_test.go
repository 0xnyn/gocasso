package redact

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

// A secret is hidden also as the key of a map, and names stay names.
func TestKeys(t *testing.T) {
	t.Parallel()
	const marked = "tr0ub4dor-9"
	token := issuedTokens()["GitHub"]
	b64 := base64.StdEncoding.EncodeToString([]byte("DB_PASSWORD=x9y8z7w6"))
	tests := map[string]struct{ in, want string }{
		"tag":          {`{"tags":{"` + marked + `":"a","Team":"b"}}`, `{"tags":{"(sensitive)":"a","Team":"b"}}`},
		"part of one":  {`{"tags":{"for-` + marked + `":"a"}}`, `{"tags":{"for-(sensitive)":"a"}}`},
		"token":        {`{"tags":{"` + token + `":"a"}}`, `{"tags":{"(sensitive)":"a"}}`},
		"base64":       {`{"tags":{"` + b64 + `":"a","x ` + b64 + `":"b"}}`, `{"tags":{"(sensitive)":"a","x (sensitive)":"b"}}`},
		"nested":       {`{"a":{"b":{"` + marked + `":{"` + token + `":1}}}}`, `{"a":{"b":{"(sensitive)":{"(sensitive)":1}}}}`},
		"list of maps": {`{"a":[{"` + marked + `":1},{"b":[{"` + token + `":2}]}]}`, `{"a":[{"(sensitive)":1},{"b":[{"(sensitive)":2}]}]}`},
		"JSON text":    {`{"a":"{\"` + marked + `\":1}"}`, `{"a":"{\"(sensitive)\":1}"}`},
		"several": {
			`{"tags":{"` + marked + `":1,"z":2,"` + token + `":3,"` + b64 + `":4}}`,
			`{"tags":{"(sensitive)":1,"z":2,"(sensitive 2)":3,"(sensitive 3)":4}}`,
		},
		"one is there": {
			`{"tags":{"` + marked + `":1,"` + token + `":2,"(sensitive)":3,"(sensitive 3)":4}}`,
			`{"tags":{"(sensitive 2)":1,"(sensitive 4)":2,"(sensitive)":3,"(sensitive 3)":4}}`,
		},
		"parts": {
			`{"tags":{"a-` + marked + `":1,"a-` + token + `":2}}`, `{"tags":{"a-(sensitive)":1,"a-(sensitive 2)":2}}`,
		},
		"names": {
			`{"tags":{"password":"","token":"","db_password":null,"API-Key":""}}`, `{"tags":{"password":"","token":"","db_password":null,"API-Key":""}}`,
		},
		// Marked words: a key that the user made up is hidden, an attribute is not.
		"weak":       {`{"tags":{"docker":1,"dev":2},"block":{"docker":3,"dev":4}}`, `{"tags":{"(sensitive)":1,"(sensitive 2)":2},"block":{"docker":3,"dev":4}}`},
		"attributes": {`{"docker":1,"` + marked + `":2}`, `{"docker":1,"` + marked + `":2}`},
	}
	for name, tt := range tests {
		var r Redactor
		for _, s := range []string{marked, "password", "db_password", "docker", "dev"} {
			r.LearnText(s)
		}
		for range 3 {
			if got := show(r.Attributes(parse(t, tt.in))); got != tt.want {
				t.Errorf("%s:\ngot  %s\nwant %s", name, got, tt.want)
			}
		}
	}
	r := Redactor{Show: true}
	r.LearnText(marked)
	if in := `{"tags":{"` + marked + `":1}}`; show(r.Attributes(parse(t, in))) != in {
		t.Error("a key was hidden although secrets are to be shown")
	}
}

// Copies of a token that is only a key are found, too.
func TestStudyOfKeys(t *testing.T) {
	t.Parallel()
	for kind, token := range issuedTokens() {
		var r Redactor
		r.Study("", parse(t, `{"tags":{"`+token+`":"x"}}`))
		if got := r.Known("is " + token); got != "is "+Placeholder {
			t.Errorf("%s: %s", kind, got)
		}
	}
}

// Masks have the keys of the plan, not the cleaned ones.
func TestMaskBehindHiddenKey(t *testing.T) {
	t.Parallel()
	var r Redactor
	r.LearnText("tr0ub4dor-9")
	got := show(r.Attributes(parse(t, `{"m":{"tr0ub4dor-9":{"a":"x","b":"y"}}}`), parse(t, `{"m":{"tr0ub4dor-9":{"a":true}}}`)))
	if want := `{"m":{"(sensitive)":{"a":"(sensitive)","b":"y"}}}`; got != want || strings.Contains(got, "tr0ub") {
		t.Errorf("got %s", got)
	}
	if got := r.Keys("tags", (*graph.Dict)(nil)); len(got) != 0 {
		t.Errorf("no map has the keys %v", got)
	}
}
