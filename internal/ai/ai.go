package ai

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/0xnyn/gocasso/internal/enrich"
)

// Options are the choices for [Annotate]. The zero value does nothing.
type Options struct {
	// Backend is asked for new suggestions; nil asks nobody.
	Backend Backend
	// SourceDir is the folder with the project's README, or "". For a remote
	// source it is the folder of the local copy.
	SourceDir string
	// SaveDir is the folder to save new suggestions in; "" does not save them.
	SaveDir string
	// SavedIn are the folders to look for saved suggestions in, which are used
	// if there are no new ones (#214). Leave it empty for a tfdata.json, which
	// is drawn as it was recorded.
	SavedIn []string
	// Strict makes it an error if the backend gives nothing that can be used.
	// Otherwise that is a warning, and the diagram is drawn without.
	Strict bool

	// View is the state as the model may see it, with other names; nil is the state
	// itself. Then Real gives the text of a suggestion the names that the state has.
	// Both are for strict mode. What is saved has the names of the view, and those are
	// understood in a saved file, too.
	View *enrich.State
	Real func(string) string

	// Output gets the reply while it arrives, and notes.
	Output Output
	// Warn gets the warnings; it may be nil.
	Warn func(string)
	// Now is the clock for the saved file; nil is the system's.
	Now func() time.Time
}

// Report says what [Annotate] did.
type Report struct {
	// Applied is what was put on the diagram.
	Applied Suggestion
	// Fresh is set if that came from the backend, not from a file.
	Fresh bool
	// File is the file that was read or written, or "".
	File string
	// Dropped is what was not used. Each was a warning too.
	Dropped []Dropped
	// Reply is all that the model said, or "".
	Reply string
	// Failure says why the backend gave nothing that can be used, or nil.
	Failure error
}

// Annotate asks the backend for suggestions about the finished graph of st, or
// takes saved ones, and applies what of them fits. It is
// generate_ai_annotations and what compile_tfdata does with its result.
//
// A backend that fails is a warning, not an error, unless opt.Strict is set.
// The end of ctx always is one: then the whole run is over.
func Annotate(ctx context.Context, st *enrich.State, opt Options) (Report, error) {
	var report Report
	warn := func(format string, args ...any) {
		if opt.Warn != nil {
			opt.Warn(fmt.Sprintf(format, args...))
		}
	}
	note := func(dropped []Dropped) {
		for _, d := range dropped {
			warn("%s", d)
		}
		report.Dropped = append(report.Dropped, dropped...)
	}

	var found Suggestion
	if opt.Backend != nil {
		var dropped []Dropped
		found, dropped, report.Reply, report.Failure = suggest(ctx, st, opt)
		note(dropped)
		if report.Failure != nil {
			if err := ctx.Err(); err != nil {
				return report, fmt.Errorf("AI suggestions: %w", err)
			}
			err := fmt.Errorf("AI backend %s: %w", opt.Backend.Name(), report.Failure)
			if opt.Strict {
				return report, err
			}
			warn("%s. Continuing without new suggestions", err)
		} else {
			report.Fresh = true
			if opt.SaveDir != "" {
				path, err := found.Save(opt.SaveDir)
				if err != nil {
					warn("%s. The suggestions are used for this diagram only", err)
				} else {
					report.File = path
				}
			}
		}
	}
	if !report.Fresh && len(opt.SavedIn) > 0 {
		saved, path, dropped, err := load(st, opt.Real, opt.SavedIn...)
		if err != nil {
			warn("%s. Continuing without saved suggestions", err)
			return report, nil
		}
		found, report.File = saved, path
		note(dropped)
	}
	if found.Empty() {
		return report, nil
	}
	if opt.Real != nil {
		found = found.renamed(opt.Real)
	}
	applied, dropped, err := found.Apply(st)
	note(dropped)
	if err != nil {
		if opt.Strict {
			return report, err
		}
		warn("%s. Continuing without", err)
		return report, nil
	}
	report.Applied = applied
	return report, nil
}

// suggest gets one reply and reads it.
func suggest(ctx context.Context, st *enrich.State, opt Options) (s Suggestion, dropped []Dropped, reply string, err error) {
	if opt.View != nil {
		st = opt.View
	}
	prompt, err := NewPrompt(st, opt.SourceDir)
	if err != nil {
		return s, nil, "", err
	}
	reply, err = opt.Backend.Ask(ctx, prompt, opt.Output)
	if err != nil {
		return s, nil, reply, err
	}
	s, dropped, err = Parse(reply, st)
	if err != nil {
		return s, dropped, reply, err
	}
	if s.Empty() {
		return s, dropped, reply, errors.New("nothing in the model's reply can be used")
	}
	now := time.Now
	if opt.Now != nil {
		now = opt.Now
	}
	s.GeneratedBy = &GeneratedBy{
		Backend: opt.Backend.Name(), Model: opt.Backend.Model(),
		Timestamp: now().UTC().Format("2006-01-02T15:04:05Z"),
	}
	return s, dropped, reply, nil
}
