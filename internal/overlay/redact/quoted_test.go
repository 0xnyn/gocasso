package redact

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

// deeper puts a text into so many more JSON strings, without their own quotes.
func deeper(s string, levels int) string {
	for range levels {
		s = controls.Replace(quotes.Replace(s))
	}
	return s
}

// What is hidden in a text is hidden on each level of escaping, and what is around
// it stays as it is.
func TestQuotedSettings(t *testing.T) {
	t.Parallel()
	tests := map[string]string{ //nolint:gosec // G101: made up; the planted value is X
		`{"password": "X"}`: `{"password":"(sensitive)"}`, `{"password":"X","user":"a"}`: `{"password":"(sensitive)","user":"a"}`,
		`[{"name":"DB_PASSWORD","value":"X"}]`: `[{"name":"DB_PASSWORD","value":"(sensitive)"}]`,
		`{"a":[{"connectionString":"X"}]}`:     `{"a":[{"connectionString":"(sensitive)"}]}`,
		`{"a":"b","env":["DB_PASSWORD=X"]}`:    `{"a":"b","env":["DB_PASSWORD=(sensitive)"]}`,
		`{"password": "X", ...`:                `{"password": (sensitive), ...`,
		`"password": "X"`:                      `"password": (sensitive)`,
		`password = "X"`:                       `password = (sensitive)`,
		`DB_PASSWORD=X`:                        `DB_PASSWORD=(sensitive)`,
		`password: X`:                          `password: (sensitive)`,
		`password: "X"`:                        `password: (sensitive)`,
		`run --password X -h db`:               `run --password (sensitive) -h db`,
		`run --password "X" -h db`:             `run --password (sensitive) -h db`,
		`password="X, no end`:                  `password=(sensitive)`,
		`postgres://app:X@db/app`:              `postgres://app:(sensitive)@db/app`,
	}
	for in, want := range tests {
		for _, planted := range []string{"tr0ub4dor", `two words`, `q"u\o`, `end\`} {
			value, _ := json.Marshal(planted)
			text := strings.ReplaceAll(in, `"X"`, string(value))
			if strings.Contains(text, "X") {
				if planted != "tr0ub4dor" {
					continue // it needs quotes
				}
				text = strings.ReplaceAll(text, "X", planted)
			}
			for levels := 1; levels < 5; levels++ {
				for _, around := range [][2]string{{"", ""}, {`é C:\dir "`, `" \n and "so" on\`}, {"first\n\"", "\"\tlast"}} {
					var r Redactor
					got, want := r.Text(around[0]+deeper(text, levels)+around[1]), around[0]+deeper(want, levels)+around[1]
					if got != want {
						t.Errorf("%d levels of %s\ngot  %s\nwant %s", levels, text, got, want)
					}
				}
			}
		}
	}
}

// The value is learnt as it is, so that copies of it are found.
func TestStudyOfQuoted(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`{"password":"tr0ub\"4dor"}`, `"password": "tr0ub\"4dor" and`, `password = "tr0ub\"4dor"`} {
		for levels := 1; levels < 4; levels++ {
			var r Redactor
			attrs := &graph.Dict{}
			attrs.Set("note", graph.Str("see "+deeper(in, levels)+" there"))
			r.Study("", attrs)
			if got := r.Known(`is tr0ub"4dor!`); got != "is "+Placeholder+"!" {
				t.Errorf("%d levels of %s: %s", levels, in, got)
			}
		}
	}
	var r Redactor
	r.Study("", parse(t, `{"note":"it has \\\"PASSWORD=tr0ub4dor\\\" set"}`))
	if got := r.Known("is tr0ub4dor!"); got != "is "+Placeholder+"!" {
		t.Errorf("got %s", got)
	}
}

// Some programs write quotes in JSON as codes.
func TestCodedQuotes(t *testing.T) {
	t.Parallel()
	coded := func(s string, levels int) string { return deeper(strings.ReplaceAll(s, `"`, `\u0022`), levels-1) }
	for levels := 1; levels < 4; levels++ {
		var r Redactor
		for in, want := range map[string]string{
			`{"password": "x9","a":"b"}`: `{"password":"(sensitive)","a":"b"}`, `password = "x9"`: `password = (sensitive)`,
		} {
			if got := r.Text("so " + coded(in, levels) + " on"); got != "so "+deeper(want, levels)+" on" {
				t.Errorf("%d levels of %s: %s", levels, in, got)
			}
		}
		if in := "so " + coded(`{"a": "b"}`, levels) + " on"; r.Text(in) != in {
			t.Errorf("%s became %s", in, r.Text(in))
		}
	}
}

func TestQuotedStays(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		`{ "a" : 1 }`, `say { "a" : 1, "password": "", "token": null, "secret_arn": "arn:aws:x:eu-west-1:123456789012:secret:y"} now`,
		`{"password": "${var.password}", "note": "caf\u00e9 a\/b"}`, `[[{"a": "]"}, "{"]`, `{"a`, `[{"`,
	} {
		for levels := range 5 {
			in := "it is " + deeper(s, levels) + " in C:\\dir\\"
			var r Redactor
			if got := r.Text(in); got != in {
				t.Errorf("%q became %q", in, got)
			}
		}
	}
}

// JSON may have \/ for the slashes of base64, and \u002b for plus signs.
func TestEscapedSlashes(t *testing.T) {
	t.Parallel()
	script := "??>?~~DB_PASSWORD=tr0ubadour-9 ??>?~~ \u00ff\u00fe\u00ff>>>???"
	plain := base64.StdEncoding.EncodeToString([]byte(script))
	compressed := ""
	for i := 0; !strings.Contains(compressed, "/") || !strings.Contains(compressed, "+"); i++ {
		compressed = zipped(t, script+strings.Repeat("z", i)+string(rune('a'+i%26)))
	}
	if !strings.Contains(plain, "/") {
		t.Fatal("no slash in ", plain)
	}
	for form, code := range map[string]string{"plain": plain, "gzip": compressed} {
		for name, change := range map[string]*strings.Replacer{
			"slash": strings.NewReplacer("/", `\/`), "twice": strings.NewReplacer("/", `\\\/`), "codes": strings.NewReplacer("/", `\u002F`, "+", `\u002b`, "=", `\u003d`),
		} {
			written := change.Replace(code)
			for _, before := range []string{"", "it is ", `{"a": "`, `{\"a\": \"`, `x\n`} {
				var r Redactor
				in := before + written + `" and more`
				if got := r.Text(in); strings.Contains(got, written[8:20]) || !strings.HasPrefix(got, before+Placeholder) || !strings.HasSuffix(got, `" and more`) {
					t.Errorf("%s, %s: %s became %s", form, name, in, got)
				}
			}
		}
	}
}

// Keys of values that belong together are numbered as one.
func TestKeysOfGroup(t *testing.T) {
	t.Parallel()
	var r Redactor
	for _, s := range []string{"tr0ub4dor-1", "tr0ub4dor-2", "tr0ub4dor-3"} {
		r.LearnText(s)
	}
	before, after := parse(t, `{"t":{"tr0ub4dor-1":1,"tr0ub4dor-2":2}}`), parse(t, `{"t":{"tr0ub4dor-3":3,"tr0ub4dor-2":2}}`)
	group := []graph.Value{before, after}
	if got, want := show(r.AttributesOf(before, group)), `{"t":{"(sensitive)":1,"(sensitive 2)":2}}`; got != want {
		t.Errorf("got %s", got)
	}
	if got, want := show(r.AttributesOf(after, group)), `{"t":{"(sensitive 3)":3,"(sensitive 2)":2}}`; got != want {
		t.Errorf("got %s", got)
	}
}
