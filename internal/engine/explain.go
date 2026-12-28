package engine

import (
	"errors"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/explain"
)

// Explain says why nodes and links are in the diagram, or what became of them.
// The report must be that of a [Compile] with Options.Explain. A query is a
// Terraform address, without an index for all instances, the path of a module, the
// name of a node, or a link written "a -> b". For each that nothing ever was
// named, the error has a line with similar names; the text has the answers to the
// others all the same.
//
// It also says which corrections the node or link depends on. That is found by
// leaving out one at a time, so it is the effect and not a guess.
func Explain(report Report, queries ...string) (string, error) {
	if report.history == nil {
		return "", errors.New("explain: the history was not recorded")
	}
	if report.strict != nil { // names copied from an output of strict mode
		queries = slices.Clone(queries)
		for i, q := range queries {
			queries[i] = report.strict.Real(q)
		}
	}
	answers, err := report.history.WithLeftOut(leftOut(report)).ExplainAll(queries...)
	var texts []string
	for _, a := range answers {
		if a.Err != nil {
			continue
		}
		texts = append(texts, a.Text(func(x explain.Explanation) string {
			text := ""
			if lines := between(x, report.chains); len(lines) > 0 {
				text = "  Between units:\n    " + strings.Join(lines, "\n    ") + "\n"
			}
			if lines := correctionsOf(x, report); len(lines) > 0 {
				text += "  Corrections of TerraVision's mistakes:\n    " + strings.Join(lines, "\n    ") + "\n"
			}
			return text
		}))
	}
	if report.Redact == RedactStrict {
		for i, text := range texts {
			texts[i] = report.strict.Text(text)
		}
		if err != nil {
			err = errors.New(report.strict.Text(err.Error()))
		}
	}
	return strings.Join(texts, "\n"), err
}
