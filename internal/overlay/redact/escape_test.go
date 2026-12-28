package redact

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

// escapes are the ways in which JSON and shells write one character. What follows
// one directly is not part of it.
func escapes() []string {
	return []string{
		`\n`, `\r\n`, `\t`, `\"`, `\\n`, `\\\"`, `\/`, `\b`, `\f`, `\u000a`, `\U0000000a`, `\x0a`, `\012`, `\0`, `\e`, `\n\n`,
	}
}

// Encoded text is found directly behind an escape: the n of \n is a letter of
// base64, and must not be read as its first one.
func TestEncodedAfterEscape(t *testing.T) {
	t.Parallel()
	const planted = "tr0ubadour-9"
	simple := strings.NewReplacer(`\/`, "/", `\u000a`, `\n`)
	script := "#!/bin/sh\nexport DB_PASSWORD=" + planted + "\n"
	for form, code := range map[string]string{
		"base64": base64.StdEncoding.EncodeToString([]byte(script)), "url base64": base64.RawURLEncoding.EncodeToString([]byte(script)),
		"gzip": zipped(t, script), "twice": base64.StdEncoding.EncodeToString([]byte(zipped(t, script))),
		"token": issuedTokens()["GitHub"], "JWT": issuedTokens()["JWT"],
	} {
		for _, esc := range escapes() {
			for name, text := range map[string]string{
				"prose":  `the unit gets {"content": "first` + esc + code + `"} at boot`,
				"quoted": `{\"content\": \"first` + esc + code + `\"}`,
				"start":  esc + code,
			} {
				attrs := &graph.Dict{}
				attrs.Set("description", graph.Str(text))
				var r Redactor
				got := string(r.Attributes(attrs).Get("description").(graph.Str))
				// JSON that changes is written anew, with the shortest escapes.
				if strings.Contains(got, code) || !strings.Contains(got, esc+Placeholder) && !strings.Contains(got, simple.Replace(esc)+Placeholder) {
					t.Errorf("%s after %s, %s: %s", form, esc, name, got)
				}
			}
		}
	}
}

// A backslash is not always an escape, and what has no secret stays.
func TestBackslashes(t *testing.T) {
	t.Parallel()
	code := base64.StdEncoding.EncodeToString([]byte("DB_PASSWORD=tr0ubadour-9"))
	var r Redactor
	if got, want := r.Text(`see C:\`+code+` there`), `see C:\`+Placeholder+` there`; got != want {
		t.Errorf("got %s", got)
	}
	for _, s := range []string{
		`say {"a": "\n` + base64.StdEncoding.EncodeToString([]byte("echo hello world")) + `"} now`, `C:\nginx\conf\user_data1`, `a\`, `\u00`, `\12345678`,
	} {
		if got := r.Text(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}
