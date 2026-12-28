package redact

import (
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Study learns the secrets in a value that nothing marks: those that would be
// hidden for the name of their attribute or for their form. Copies of them
// elsewhere are then hidden as well, as [Redactor.Learn] does it for marked ones.
//
// A name is a weaker sign than a mark, so what is likely to be a common word, or
// the name of something, is not learnt; see [telling].
func (r *Redactor) Study(name string, v graph.Value) {
	if r.Show || r.Strict != nil || v == nil {
		return
	}
	probe := Redactor{hides: func(name, secret string) {
		if !identifies(name) && telling(secret) {
			r.LearnText(secret)
		}
	}}
	_ = probe.value(name, v, nil, look{})
}

// tell passes on one secret.
func (r *Redactor) tell(name, secret string) {
	if r.hides != nil {
		r.hides(name, secret)
	}
}

// report passes on the texts in a value that is being hidden, and the secrets in
// those texts.
func (r *Redactor) report(name string, v graph.Value, l look) {
	if r.hides == nil {
		return
	}
	switch v := v.(type) {
	case graph.Str:
		text := strings.Trim(strings.TrimSpace(string(v)), `"'`)
		l = l.begin()
		if isScript(snake(name)) {
			// Not the script, but what it has in it.
			if plain, ok, _ := l.decode(text); ok {
				text = plain
			}
		} else {
			r.tell(name, text)
		}
		if !l.end() {
			_ = r.text(text, l.deeper()) // the password in the URL of a connection_string
		}
	case *graph.Dict:
		for key, x := range v.All() {
			if isValueKey(key) {
				key = name
			}
			r.report(key, x, l)
		}
	case *graph.List, *graph.Set:
		for _, x := range items(v) {
			r.report(name, x, l)
		}
	}
}

// identifies reports whether an attribute with a secret name says which secret is
// meant, and not what it is: secret_id, token_url, secret_region. Such names are
// used all over a configuration.
var identifier = regexp.MustCompile(`_(ids?|names?|arns?|uris?|urls?|region|path|prefix|key_id|type|mode|class|file|label|description|store|manager|provider)$`)

func identifies(name string) bool {
	s := strings.Trim(snake(strings.TrimSpace(name)), "_")
	return identifier.MatchString(s) && !strings.HasSuffix(s, "access_key_id")
}

var (
	letters = regexp.MustCompile(`^[A-Za-z]+$`)
	digits  = regexp.MustCompile(`^[0-9]{1,8}$`)
	// place is a region or zone, an address range, or a version.
	place = regexp.MustCompile(`^(?:[a-z]{2,}(?:-[a-z]+)+-?[0-9][a-z]?|[0-9.:/]+|v?[0-9]+(?:\.[0-9]+)+)$`)
	// inCode is a reference as it stands in the code, without ${}.
	inCode = regexp.MustCompile(`^(?:(?:aws|azurerm|azuread|google|random|tls|module|data|var|local|each|count|path|kubernetes|vault)[a-z0-9_]*\.|/?[a-z_]+/[a-z0-9_-]+$)`)
	webURL = regexp.MustCompile(`^https?://[^@\s]*$`)
)

// telling reports whether a value can be looked for in all other texts without
// hiding what has nothing to do with it. Marked values do not need this test.
func telling(secret string) bool {
	switch {
	case len(secret) < minPart, strings.Contains(secret, "${"), strings.Contains(secret, Placeholder), isWord(secret):
		return false
	case arn.MatchString(secret), digits.MatchString(secret), place.MatchString(secret), inCode.MatchString(secret), webURL.MatchString(secret):
		return false
	case letters.MatchString(secret):
		return len(secret) >= 8 && !common(strings.ToLower(secret))
	}
	return true
}

// common reports whether a word of eight and more letters is one that people take
// for a password in an example, and that means something else in the same project.
func common(word string) bool {
	switch word {
	case "postgres", "postgresql", "password", "production", "development", "database", "administrator",
		"terraform", "disabled", "username", "sensitive", "kubernetes", "secretsmanager", "opaque",
		"generated", "application", "container", "encrypted", "credentials", "parameter", "securestring",
		"undefined":
		return true
	}
	return false
}
