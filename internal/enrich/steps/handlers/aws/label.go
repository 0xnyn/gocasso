package awshandlers

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// cardLabel is pretty_name for an AgentCore gateway or runtime, the only nodes
// whose label a handler needs. Left out is what other types only can reach:
// zones, regions, nodes of no provider, and labels taken from the module. So are
// the global options for resource names, which are not part of a graph.
//
// Upstream quirk (KW-123): a module or resource name containing, say, "empty" or "random"
// gives a blank label. Those words mean types that are neither of the two, so with
// the correction no name is blank. st can be nil, for what the reference does.
func cardLabel(st *enrich.State, env enrich.Env, node string) string {
	if slices.ContainsFunc(env.Common.Tables.UnlabelledKeywords, func(word string) bool { return strings.Contains(node, word) }) {
		if st == nil || !st.Corrects(enrich.KW123) {
			return " "
		}
		st.MarkCorrected(enrich.KW123)
	}
	tables := &env.Rules.Tables
	if p := string(graph.ProviderForResource(node)); p != env.Rules.Name {
		// A module named like another provider's type (google_x) decides
		other, err := rules.Lookup(p)
		if err != nil {
			handlers.Raise("%v", err)
		}
		tables = &other.Tables
	}
	key := graph.ForeachKeyWords(node)
	name := strings.ReplaceAll(node, "tv_", "")
	for _, prefix := range env.Common.Tables.ProviderPrefixes {
		name = strings.ReplaceAll(name, prefix.Key, "")
	}
	name = strings.ReplaceAll(firstPart(graph.NoModuleNoNumberName(name), "~"), "-", "_")
	m := labelParts.FindStringSubmatch(name)
	if m == nil {
		return string([]rune(name)[:min(40, len([]rune(name)))])
	}
	instance := m[2]
	if slices.Contains(env.Common.Tables.PlaceholderNames, instance) {
		instance = ""
	}
	kind, instance := typeAndInstance(m[1], instance, tables)
	if key != "" {
		instance = key
	}
	l := labeller{env, tables}
	return fitToCard(joinTypeAndInstance(
		l.title(strings.ReplaceAll(kind, "_", " "), true),
		l.title(strings.ReplaceAll(instance, "_", " "), false)))
}

var labelParts = regexp.MustCompile(`\A([a-z0-9_]+)(?:\.([A-Za-z0-9_]+))?\n?\z`)

// typeAndInstance is _resolve_resource_label: the words for a type, and the
// instance name unless it only repeats the type.
func typeAndInstance(resourceType, instance string, tables *rules.Tables) (string, string) {
	squashed := strings.ReplaceAll(instance, "_", "")
	if text := lookup(tables.NameReplacements, resourceType); text != "" {
		if squashed == resourceType {
			instance = ""
		}
		return text, instance
	}
	service, suffix, _ := strings.Cut(resourceType, "_")
	text := service
	for _, r := range tables.NameReplacements {
		if r.Key == service { // the replacement can be ""
			text = r.Value
		}
	}
	squashed = strings.ToLower(squashed)
	if squashed == service || squashed == strings.ToLower(strings.ReplaceAll(text, " ", "")) {
		instance = ""
	}
	return strings.TrimSpace(text + " " + suffix), instance
}

// lookup returns the value of a key in a table, or "".
func lookup(table []model.Pair, key string) string {
	for _, p := range table {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

type labeller struct {
	env    enrich.Env
	tables *rules.Tables
}

var notWord = regexp.MustCompile(`[^\p{L}\p{N}_]`)

// title is _title_case_dedup: words with capitals, acronyms and brand names in
// their own spelling, and with dedup none twice.
func (l labeller) title(text string, dedup bool) string {
	var words []string
	seen := map[string]bool{}
	for _, word := range strings.Split(text, " ") {
		key := strings.ToLower(notWord.ReplaceAllString(word, ""))
		if key == "" {
			continue
		}
		out := lookup(l.env.Common.Tables.BrandCasing, key)
		if out == "" {
			out = pyTitle(word)
			for _, acronym := range l.tables.AcronymsList {
				if strings.ToLower(acronym) == key {
					out = strings.ToUpper(acronym)
				}
			}
		}
		if !dedup || !seen[strings.ToLower(out)] {
			seen[strings.ToLower(out)] = true
			words = append(words, out)
		}
	}
	return strings.Join(words, " ")
}

// pyTitle is str.title(): a capital wherever a letter follows something else.
func pyTitle(s string) string {
	afterLetter := false
	return strings.Map(func(r rune) rune {
		wasAfter := afterLetter
		afterLetter = unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r)
		if wasAfter {
			return unicode.ToLower(r)
		}
		return unicode.ToTitle(r)
	}, s)
}

// joinTypeAndInstance is _join_type_and_instance: the type, then the words of
// the instance name that do not repeat it.
func joinTypeAndInstance(kind, instance string) string {
	types, words := strings.Fields(kind), strings.Fields(instance)
	if len(types) == 0 {
		return instance
	}
	lower := strings.Fields(strings.ToLower(kind))
	repeats := func(w string) bool { return slices.Contains(lower, strings.ToLower(w)) }
	if !slices.ContainsFunc(words, func(w string) bool { return !repeats(w) }) {
		return kind
	}
	for i, w := range words {
		w := strings.ToLower(w)
		completes := w == lower[0] && w != lower[len(lower)-1] && i == len(words)-1
		if !repeats(w) || completes {
			types = append(types, words[i])
		}
	}
	return strings.Join(types, " ")
}

// cardChars is _card_chars for AWS and GCP at the default font and icon size.
const cardChars = 18

// fitToCard is _fit_to_card with its defaults: at most two lines of cardChars,
// what is left over cut with an ellipsis.
func fitToCard(text string) string {
	size := func(s string) int { return len([]rune(s)) }
	cut := func(s string) string {
		if size(s) <= cardChars {
			return s
		}
		return strings.TrimRightFunc(string([]rune(s)[:cardChars-3]), unicode.IsSpace) + "..."
	}
	var lines []string
	for _, word := range strings.Fields(text) {
		if n := len(lines); n > 0 && size(lines[n-1])+1+size(word) <= cardChars {
			lines[n-1] += " " + word
		} else {
			lines = append(lines, word)
		}
	}
	for i := range lines {
		lines[i] = cut(lines[i])
	}
	if n := len(lines); n > 1 && size(lines[n-1]) <= 4 {
		if at := strings.LastIndex(lines[n-2], " "); at >= 0 {
			lines[n-1] = lines[n-2][at+1:] + " " + lines[n-1]
			lines[n-2] = lines[n-2][:at]
		}
	}
	if len(lines) > 2 {
		lines = []string{lines[0], cut(strings.Join(lines[1:], " "))}
	}
	return strings.Join(lines, "\n")
}
