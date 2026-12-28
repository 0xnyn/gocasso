package redact

import (
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
)

// within fails the test if f takes longer than a generous limit. A stack overflow
// cannot be caught: it ends the test program.
func within(t *testing.T, limit time.Duration, f func()) {
	t.Helper()
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		f()
	}()
	select {
	case p := <-done:
		if p != nil {
			t.Fatalf("panic: %v", p)
		}
	case <-time.After(limit):
		t.Fatalf("not done after %s", limit)
	}
}

// issuedTokens have the forms that are recognised; all are made up.
func issuedTokens() map[string]string {
	fake := strings.Repeat("FAKEfake01", 4)
	return map[string]string{
		"GitHub": "ghp_" + fake, "GitHub fine-grained": "github_pat_" + fake, "GitLab": "glpat-" + fake, "Slack": "xoxb-" + fake,
		"JWT": "eyJ" + fake + ".eyJ" + fake + "." + fake,
	}
}

// A token was found again in itself, for ever, when a value was studied.
func TestStudyOfTokens(t *testing.T) {
	t.Parallel()
	for name, token := range issuedTokens() {
		for shape, attrs := range map[string]string{
			"tag": `{"tags":{"deploy":"` + token + `"}}`, "in words": `{"notes":"use ` + token + ` here"}`,
			"password": `{"password":"` + token + `"}`, "setting": `{"env":"TOKEN=` + token + `"}`,
			"URL": `{"url":"https://me:` + token + `@example.com"}`, "script": `{"user_data":"export T=` + token + `"}`,
			"twice": `{"a":"` + token + ` ` + token + `"}`,
		} {
			within(t, 10*time.Second, func() {
				var r Redactor
				r.Study("", parse(t, attrs))
				if got := show(r.Attributes(parse(t, attrs))); strings.Contains(got, token) || !strings.Contains(got, Placeholder) {
					t.Errorf("%s, %s: %s", name, shape, got)
				}
				// What was learnt is found where only what is known is replaced.
				if got := r.Known("is " + token); got != "is "+Placeholder {
					t.Errorf("%s, %s: not learnt: %s", name, shape, got)
				}
			})
		}
	}
}

// nest wraps a text in layers, and returns all the forms it had on the way that
// give the secret away.
func nest(t *testing.T, random *rand.Rand, s string, layers int) (string, []string) {
	t.Helper()
	forms := []string{s}
	for range layers {
		switch random.IntN(8) {
		case 0:
			s = base64.StdEncoding.EncodeToString([]byte(s))
			forms = append(forms, s)
		case 1:
			s = base64.RawURLEncoding.EncodeToString([]byte(s))
			forms = append(forms, s)
		case 2:
			s = zipped(t, s)
			forms = append(forms, s)
		case 3:
			d := &graph.Dict{}
			d.Set("note", graph.Str(s))
			s = show(d)
		case 4:
			s = graph.PyRepr(graph.NewList(graph.Str("x"), graph.Str(s)))
		case 5:
			s = "run " + s + " now"
		case 6:
			s = "DB_PASSWORD=" + s
		case 7:
			s += " " + s
		}
	}
	return s, forms
}

// Whatever the nesting, also deeper than is looked: no panic, an end in good time,
// and no secret in what comes out.
func TestNestedSecrets(t *testing.T) {
	t.Parallel()
	token := issuedTokens()["GitHub"]
	for seed := range uint64(1500) {
		random := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // the same each time
		in, forms := nest(t, random, token, random.IntN(2*maxDepth))
		within(t, 20*time.Second, func() {
			attrs := &graph.Dict{}
			attrs.Set("tag", graph.Str(in))
			var r Redactor
			r.Study("", attrs)
			for how, got := range map[string]string{"with study": show(r.Attributes(attrs)), "without": new(Redactor).Text(in)} {
				for _, form := range forms {
					if strings.Contains(got, form) {
						t.Errorf("seed %d, %s: %.300s has %.60s", seed, how, got, form)
					}
				}
			}
		})
	}
}

// What is below the last layer is hidden, not shown.
func TestTooDeepIsHidden(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(string) string{
		"base64": func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) },
		"gzip":   func(s string) string { return zipped(t, s) },
		"JSON":   func(s string) string { return show(graph.NewList(graph.Str(s))) },
	} {
		s := "nothing secret in here"
		for range maxDepth {
			s = wrap(s)
		}
		var r Redactor
		if got := r.Text(s); got != s {
			t.Errorf("%s: %d layers are not looked through: %.80s", name, maxDepth, got)
		}
		if got := r.Text(wrap(s)); !strings.Contains(got, Placeholder) || strings.Contains(got, "nothing") {
			t.Errorf("%s: %d layers became %.80s", name, maxDepth+1, got)
		}
	}
}

// A replacement is not a secret itself: the second time changes nothing.
func TestRedactedTextStays(t *testing.T) {
	t.Parallel()
	var r Redactor
	r.LearnText("sensitive") // a password like any other
	r.LearnText("tr0ubadour")
	for in, want := range map[string]string{ //nolint:gosec // made up
		"password=x9":                "password=(sensitive)",
		"the sensitive tr0ubadour":   "the (sensitive) (sensitive)",
		`{"password":"x9","a":"b"}`:  `{"password":"(sensitive)","a":"b"}`,
		"--token x9 --password y":    "--token (sensitive) --password (sensitive)",
		"postgres://app:x9@db:1/app": "postgres://app:(sensitive)@db:1/app",
	} {
		once := r.Text(in)
		if again := r.Text(once); once != want || again != once {
			t.Errorf("%q became %q, then %q", in, once, again)
		}
	}
}

// Long and self-similar texts, and small ones that unpack to much.
func TestHostileTexts(t *testing.T) {
	t.Parallel()
	bomb := zipped(t, strings.Repeat("a", 3<<20))
	bombs := zipped(t, strings.Repeat(bomb+" ", 500))
	token := issuedTokens()["GitHub"]
	for name, s := range map[string]string{
		"long token":     "ghp_" + strings.Repeat("a", 1<<18),
		"long JWT":       "eyJ" + strings.Repeat("a", 1<<17) + ".eyJ" + strings.Repeat("a", 1<<17) + ".",
		"tokens":         strings.Repeat(token+" ", 1<<12),
		"tokens joined":  strings.Repeat("ghp_", 1<<16),
		"settings":       strings.Repeat("password=", 1<<14) + "x",
		"names":          strings.Repeat("password", 1<<15),
		"options":        strings.Repeat("--password ", 1<<14),
		"URLs":           strings.Repeat("://a:", 1<<15) + "b@",
		"open lists":     strings.Repeat("[", 1<<18),
		"lists":          strings.Repeat("[", 9000) + `"` + token + `"` + strings.Repeat("]", 9000),
		"quotes":         strings.Repeat(`password="`, 1<<14),
		"base64 of same": strings.Repeat("YWFh", 1<<16),
		"escaped lists":  strings.Repeat("[", 1<<17) + `\"a\"` + strings.Repeat("[ ", 1<<16),
		"escaped quotes": strings.Repeat(`password=\"`, 1<<14),
		"open objects":   strings.Repeat(`{\"a\": `, 1<<14),
		"objects":        strings.Repeat(`{\"password\": \"x\"} `, 1<<13),
		"backslashes":    strings.Repeat(`\`, 1<<17) + `"password` + strings.Repeat(`\`, 1<<17) + `"`,
		"slashes":        strings.Repeat(`YWFh\/`, 1<<14),
		"entities":       strings.Repeat("&amp;quot;", 1<<14),
		"nested escapes": strings.Repeat("%2525252525", 1<<14),
		"both":           strings.Repeat("&amp;%2526quot;", 1<<13),
		"elements":       strings.Repeat("<password>", 1<<14),
		"closed":         strings.Repeat("<password>a</password>", 1<<13),
		"brackets":       strings.Repeat("password=[", 1<<14),
		"blocks":         strings.Repeat("password: |\n  a\n", 1<<13),
		"blank lines":    strings.Repeat("password:\n\n\n\n", 1<<13),
		"clients":        strings.Repeat("mysql -p ", 1<<14),
		"lines":          strings.Repeat("YWFhYWFhYWFhYWFhYWFhYWFh\n", 1<<13),
		"many bombs":     strings.Repeat(bomb+" ", 100),
		"nested bombs":   bombs,
	} {
		within(t, slower*60*time.Second, func() {
			start := time.Now()
			attrs := &graph.Dict{}
			attrs.Set("tag", graph.Str(s))
			attrs.Set("password", graph.Str(s))
			var r Redactor
			r.Study("", attrs)
			if out := show(r.Attributes(attrs)); strings.Contains(out, token) {
				t.Errorf("%s: the token is still there", name)
			}
			t.Logf("%s: %d bytes in %s", name, len(s), time.Since(start).Round(time.Millisecond))
		})
	}
	// A secret behind the part that is unpacked.
	for _, s := range []string{
		zipped(t, strings.Repeat("a", maxPlain)+" "+token), fmt.Sprint(bomb, " ", bomb, " ", zipped(t, token)),
	} {
		var r Redactor
		got := r.Text(s)
		if i := strings.LastIndex(s, " "); !strings.Contains(got, Placeholder) || strings.Contains(got, s[i+1:]) {
			t.Errorf("%.80s", got)
		}
	}
}

func FuzzText(f *testing.F) {
	for _, token := range issuedTokens() {
		f.Add(token)
		f.Add(base64.StdEncoding.EncodeToString([]byte(`{"password":"` + token + `"}`)))
	}
	f.Fuzz(func(t *testing.T, s string) {
		within(t, 20*time.Second, func() {
			attrs := &graph.Dict{}
			attrs.Set("tag", graph.Str(s))
			var r Redactor
			r.Study("", attrs)
			_ = r.Attributes(attrs)
		})
	})
}
