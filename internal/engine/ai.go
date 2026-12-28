package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/0xnyn/gocasso/internal/ai"
	"github.com/0xnyn/gocasso/internal/enrich"
)

// AIOptions say whether a language model makes suggestions for the diagram, and
// which. Its other settings come from Ingest.Env. See docs/workflows/ai/suggestions.md.
//
// Without a backend, suggestions that an earlier run saved are used, from
// Steps.WorkDir or the folder with the code. That is for Terraform code and plan
// files only.
type AIOptions struct {
	// Backend is one of [AIBackends] (--ai-annotate), or "" for none.
	Backend string
	// OllamaHost and OllamaModel win over the environment (--ollama-host,
	// --ollama-model).
	OllamaHost, OllamaModel string
	// Strict makes it an error if there are no new suggestions (--ai-strict).
	Strict bool
	// Preview only finds out what would be sent, for Report.AIPreview, and uses
	// no network (--ai-preview).
	Preview bool
	// Reply takes the pieces of the model's reply as they arrive; it may be nil.
	Reply func(string)
}

// AIBackends returns the names of the services that can run a language model.
func AIBackends() []string { return ai.Backends() }

// CheckAI returns an error for an unknown backend, before any work is done.
func CheckAI(backend string) error {
	_, _, err := ai.ConfigFrom(backend, nil)
	return err
}

// advisor applies suggestions to a graph.
type advisor struct {
	opt     Options
	report  *Report
	backend ai.Backend // nil if none is asked
}

// newAdvisor finds out whether the backend can be reached, before the work that
// comes first. If not, that is a warning, unless opt.AI.Strict is set.
func newAdvisor(ctx context.Context, opt Options, report *Report) (*advisor, error) {
	a := &advisor{opt: opt, report: report}
	if opt.AI.Backend == "" {
		if opt.AI.Preview || opt.AI.Strict {
			return nil, errors.New("AI suggestions: no backend was chosen")
		}
		return a, nil
	}
	cfg, warnings, err := ai.ConfigFrom(opt.AI.Backend, opt.Ingest.Env)
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		report.warn(w)
	}
	if opt.AI.OllamaHost != "" {
		cfg.OllamaHost = opt.AI.OllamaHost
	}
	if opt.AI.OllamaModel != "" {
		cfg.OllamaModel = opt.AI.OllamaModel
	}
	backend, err := ai.New(cfg)
	if err != nil {
		return nil, err
	}
	if !opt.AI.Preview {
		reached, err := backend.Check(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			err = fmt.Errorf("AI backend %s: %w", backend.Name(), err)
			if opt.AI.Strict {
				return nil, err
			}
			report.warn(err.Error() + ". Continuing without new suggestions")
			return a, nil
		}
		a.say(reached)
	}
	a.backend = backend
	return a, nil
}

func (a *advisor) say(message string) {
	if a.opt.Ingest.Progress != nil && message != "" {
		a.opt.Ingest.Progress(message)
	}
}

// advise puts suggestions on a finished graph.
func (a *advisor) advise(ctx context.Context, st *enrich.State, sourceDir string, savedIn []string) error {
	var view *enrich.State // what the model may see, if that is less
	var names func(string) string
	if strict := a.report.strict; strict != nil && a.report.Redact == RedactStrict {
		view, names = strict.State(st), strict.Real
	}
	if a.opt.AI.Preview {
		prompt, err := ai.NewPrompt(cmp.Or(view, st), sourceDir)
		if err != nil {
			return err
		}
		preview, err := a.backend.Preview(prompt)
		if err != nil {
			return fmt.Errorf("AI backend %s: %w", a.backend.Name(), err)
		}
		a.report.AIPreview = "Redaction: " + redactionText(a.report.Redact) + "\n" + preview.String()
		return nil
	}
	if a.backend != nil {
		a.say(fmt.Sprintf("Asking %s (%s) for suggestions..", a.backend.Name(), a.backend.Model()))
	}
	done, err := ai.Annotate(ctx, st, ai.Options{
		Backend: a.backend, SourceDir: sourceDir, SaveDir: a.opt.Steps.WorkDir, SavedIn: savedIn, Strict: a.opt.AI.Strict,
		View: view, Real: names,
		Output: ai.Output{Text: a.opt.AI.Reply, Note: a.say}, Warn: a.report.warn,
	})
	if err != nil {
		return err
	}
	if view != nil {
		a.report.strict.AllowTexts(done.Applied.Texts()...)
	}
	switch {
	case done.Fresh && done.File != "":
		a.say("AI suggestions: " + done.Applied.Summary() + ". Saved in " + done.File)
	case done.File != "" && !done.Applied.Empty():
		a.say("Using the AI suggestions saved in " + done.File)
	}
	return nil
}
