package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
	"github.com/0xnyn/gocasso/internal/overlay"
)

// The modes of hiding, for Options.Redact.
const (
	// RedactStandard hides what Terraform marks and what can be recognised as a secret.
	RedactStandard = "standard"
	// RedactStrict hides every text of the plan and the code that is not of one of a few
	// kinds, and the keys of instances. See [overlay.Strict].
	RedactStrict = "strict"
)

// RedactVariable is the variable of the environment for the mode.
const RedactVariable = "GOCASSO_REDACT"

// ownFile is the settings file in a folder with code, and redactKey the key in it.
const (
	ownFile   = "gocasso.yml"
	redactKey = "redact"
)

// RedactModes returns the names of the modes, the default first.
func RedactModes() []string { return []string{RedactStandard, RedactStrict} }

// ParseRedact returns the mode that a text names, or an error. "" is "", for a mode that
// is not chosen.
func ParseRedact(mode string) (string, error) {
	switch m := strings.ToLower(strings.TrimSpace(mode)); m {
	case "", RedactStandard, RedactStrict:
		return m, nil
	}
	return "", fmt.Errorf("unknown redaction %q; there are %s", mode, strings.Join(RedactModes(), ", "))
}

// RedactFrom reads the mode from an environment; "" if it is not set there.
func RedactFrom(environ []string) (string, error) {
	mode, err := ParseRedact(tfexec.Getenv(environ, RedactVariable))
	if err != nil {
		return "", fmt.Errorf("%s: %w", RedactVariable, err)
	}
	return mode, nil
}

// errShown says that two choices contradict each other.
func errShown(choice string) error {
	return fmt.Errorf("%s shows secrets, and the redaction is strict; use one of the two", choice)
}

func (o Options) checkRedact() error {
	mode, err := ParseRedact(o.Redact)
	if err == nil && mode == RedactStrict && o.DebugUnredacted {
		return errShown("--debug-unredacted")
	}
	return err
}

// redaction decides on the mode, before anything is written: the user's choice, or
// what a gocasso.yml in one of the folders says.
func (c *compiler) redaction(st *enrich.State, folders ...string) error {
	if c.Redact == "" {
		for _, dir := range folders {
			mode, err := redactIn(dir)
			if err != nil {
				return err
			}
			if mode == RedactStrict {
				c.report.Redact = RedactStrict
				c.Ingest.Progress("Strict redaction, as " + filepath.Join(dir, ownFile) + " says")
				break
			}
		}
	}
	if c.report.Redact == RedactStrict && c.DebugUnredacted {
		return errShown("--debug-unredacted")
	}
	return c.report.learnNames(st, c.Options)
}

// redactIn returns the mode in the gocasso.yml of a folder, or "". Unlike annotations
// it is read in every profile. A file that is no YAML is reported where annotations
// are read.
func redactIn(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	file := filepath.Join(dir, ownFile)
	data, err := os.ReadFile(file) //nolint:gosec // in the folder with the code
	if err != nil {
		return "", nil //nolint:nilerr // most folders have none
	}
	v, err := annot.DecodeYAML(data)
	if err != nil {
		return "", nil //nolint:nilerr // see above
	}
	d, _ := v.(*graph.Dict)
	if !d.Has(redactKey) {
		return "", nil
	}
	mode, err := ParseRedact(graph.PyStr(d.Get(redactKey)))
	if err != nil {
		return "", fmt.Errorf("%s: %s: %w", file, redactKey, err)
	}
	return mode, nil
}

// learnNames prepares strict mode, from a state before enrichment.
func (r *Report) learnNames(st *enrich.State, opt Options) error {
	if r.Redact != RedactStrict && !opt.Explain {
		return nil
	}
	strict, err := overlay.NewStrict(st)
	if err != nil {
		return fmt.Errorf("strict redaction: %w", err)
	}
	r.strict = strict
	return nil
}

func (c *compiler) dumpRedactor(st *enrich.State) plan.Redactor {
	switch {
	case c.report.Redact == RedactStrict:
		return c.report.strict.Dump()
	case c.DebugUnredacted:
		return nil
	}
	return overlay.NewDumpRedactor(st)
}

// veiled returns the finished state as everything after Compile is to see it. With
// Options.Explain nothing is drawn, and the names are changed in the answers.
func (r *Report) veiled(st *enrich.State, opt Options) *enrich.State {
	if r.Redact != RedactStrict {
		return st
	}
	for i := range r.Warnings {
		r.Warnings[i].Message = r.strict.Text(r.Warnings[i].Message)
	}
	if opt.Explain {
		return st
	}
	if u := r.Units; u != nil {
		r.Units = renamedUnits(u, r.strict)
	}
	return r.strict.State(st)
}

// renamedUnits has the names that nodes have in strict mode. The IDs of units are names
// of folders, or those in a manifest, and stay; why one is not drawn can be anything
// that Terraform said.
func renamedUnits(u *Units, s *overlay.Strict) *Units {
	out := &Units{Of: map[string]string{}}
	for node, of := range u.Of {
		out.Of[s.Address(node)] = of
	}
	if u.Boxes != nil {
		out.Boxes, out.Emptied = map[string]string{}, map[string]bool{}
		for id, node := range u.Boxes {
			out.Boxes[id] = s.Address(node)
		}
		for node, emptied := range u.Emptied {
			out.Emptied[s.Address(node)] = emptied
		}
	}
	for _, l := range u.Links {
		l.Resources = slices.Clone(l.Resources)
		for i, name := range l.Resources {
			l.Resources[i] = s.Address(name)
		}
		out.Links = append(out.Links, l)
	}
	for _, m := range u.Missing {
		m.Reason = "it could not be planned or drawn"
		out.Missing = append(out.Missing, m)
	}
	return out
}

// redactionText says for people which mode is in force.
func redactionText(mode string) string {
	if mode == RedactStrict {
		return "strict (only names from the code; no README, comments, tags or keys of instances)"
	}
	return "standard (secrets that are marked or can be recognised are hidden; others are sent)"
}
