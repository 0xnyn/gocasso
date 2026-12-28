package source

import (
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// space is \s of Python's regular expressions, for within brackets.
const space = `\s\v\x1c-\x1f\x85\p{Z}`

var (
	resourceLine  = regexp.MustCompile(`^[` + space + `]*resource[` + space + `]+"([^"]+)"[` + space + `]+"([^"]+)"[` + space + `]*\{`)
	commentLine   = regexp.MustCompile(`^[` + space + `]*(?://|#)[` + space + `]?(.*)$`)
	operatorLines = regexp.MustCompile(`\n([` + space + `]*)(&&|\|\|)`)
)

// maxComment is how many characters of a comment are kept.
const maxComment = 500

// findComments is _extract_comments_from_tf. It returns the comments right above
// a resource, by type and name, and all other lines of comments. Only # and //
// at the start of a line count, whether or not they are in a string.
func findComments(text string) (attached *graph.Dict, unattached []graph.Value) {
	attached = &graph.Dict{}
	var pending []string
	drop := func() {
		for _, line := range pending {
			unattached = append(unattached, graph.Str(line))
		}
		pending = nil
	}
	for line := range strings.FieldsFuncSeq(text, isLineEnd) { // empty lines do not matter
		if m := commentLine.FindStringSubmatch(line); m != nil {
			if comment := graph.PyStrip(m[1]); comment != "" {
				pending = append(pending, comment)
			}
			continue
		}
		if graph.PyStrip(line) == "" {
			continue
		}
		m := resourceLine.FindStringSubmatch(line)
		if m == nil {
			drop()
			continue
		}
		if len(pending) > 0 {
			comment := strings.Join(pending, " ")
			if runes := []rune(comment); len(runes) > maxComment {
				comment = string(runes[:maxComment]) + "..."
			}
			attached.SetDefault(m[1]+"."+m[2], graph.Str(comment))
			pending = nil
		}
	}
	drop()
	return attached, unattached
}

// isLineEnd is where str.splitlines splits.
func isLineEnd(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
		return true
	default:
		return false
	}
}

// joinOperatorLines is _preprocess_hcl: lines that start with && or || go to the
// end of the line before, also in heredocs.
func joinOperatorLines(text string) string {
	return operatorLines.ReplaceAllString(text, " $2")
}
