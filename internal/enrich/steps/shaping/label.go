package shaping

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// typeLabel is _service_type_label for a resource type: "ECR Repository" for
// aws_ecr_repository. The reference calls pretty_name on "<type>.x"; this is
// the path that takes for a type of the provider, except availability zones.
// [Simplify] only asks for shared services.
func typeLabel(resourceType string, env enrich.Env) string {
	name := strings.ReplaceAll(resourceType, "tv_", "")
	for _, p := range env.Common.Tables.ProviderPrefixes {
		name = strings.ReplaceAll(name, p.Key, "")
	}
	words, ok := lookup(env.Rules.Tables.NameReplacements, name)
	if !ok || words == "" {
		service, rest, _ := strings.Cut(name, "_")
		if to, ok := lookup(env.Rules.Tables.NameReplacements, service); ok {
			service = to
		}
		words = service + " " + rest
	}
	return fitToCard(titleCase(strings.ReplaceAll(words, "_", " "), env), env.Rules.Name)
}

func lookup(pairs []model.Pair, key string) (string, bool) {
	for _, p := range pairs {
		if p.Key == key {
			return p.Value, true
		}
	}
	return "", false
}

// titleCase is _title_case_dedup: words capitalised, except product names and
// acronyms, and each only once.
func titleCase(text string, env enrich.Env) string {
	var words []string
	seen := map[string]bool{}
	for w := range strings.SplitSeq(text, " ") {
		key := strings.ToLower(strings.Map(func(r rune) rune {
			if r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) {
				return r
			}
			return -1
		}, w))
		if key == "" {
			continue
		}
		out, ok := lookup(env.Common.Tables.BrandCasing, key)
		if !ok {
			out = pyTitle(w)
			isAcronym := func(a string) bool { return strings.ToLower(a) == key }
			if slices.ContainsFunc(env.Rules.Tables.AcronymsList, isAcronym) {
				out = strings.ToUpper(key)
			}
		}
		if lower := strings.ToLower(out); !seen[lower] {
			seen[lower] = true
			words = append(words, out)
		}
	}
	return strings.Join(words, " ")
}

// pyTitle is str.title: a letter is a capital unless it follows another.
func pyTitle(s string) string {
	inWord := false
	return strings.Map(func(r rune) rune {
		letter := unicode.IsLetter(r)
		switch {
		case letter && inWord:
			r = unicode.ToLower(r)
		case letter:
			r = unicode.ToTitle(r)
		}
		inWord = letter
		return r
	}, s)
}

// cardChars is _card_chars at the default font and icon size. The reference
// applies --fontsize and --iconsize only after simplifying, so labels made here
// never see them.
func cardChars(provider string) int {
	if provider == "azure" {
		return 17
	}
	return 18
}

// fitToCard is _fit_to_card for two lines: it wraps a label to the width of a
// card and cuts what does not fit.
//
// Upstream quirk (KW-103): the count that [Simplify] puts after the label is not
// included, so the last line may be wider than the card.
func fitToCard(text, provider string) string {
	width := cardChars(provider)
	cut := func(s string) string {
		if utf8.RuneCountInString(s) <= width {
			return s
		}
		return strings.TrimRightFunc(string([]rune(s)[:width-3]), unicode.IsSpace) + "..."
	}
	var lines []string
	for word := range strings.FieldsSeq(text) {
		last := len(lines) - 1
		if last >= 0 && utf8.RuneCountInString(lines[last])+1+utf8.RuneCountInString(word) <= width {
			lines[last] += " " + word
		} else {
			lines = append(lines, word)
		}
	}
	for i, line := range lines {
		lines[i] = cut(line)
	}
	// Do not leave a short word alone on the last line.
	if n := len(lines); n > 1 && utf8.RuneCountInString(lines[n-1]) <= 4 {
		if i := strings.LastIndex(lines[n-2], " "); i >= 0 {
			lines[n-2], lines[n-1] = lines[n-2][:i], lines[n-2][i+1:]+" "+lines[n-1]
		}
	}
	if len(lines) > 2 {
		lines = []string{lines[0], cut(strings.Join(lines[1:], " "))}
	}
	return strings.Join(lines, "\n")
}
