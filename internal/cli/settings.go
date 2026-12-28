package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

// A draw.io file remembers the flags that shape its picture, so that --update
// needs only the source again. What the command line says wins.

// settings returns the flags to remember, by name. The engine adds those of the
// look that it knows itself: title, sizes, names, layout.
func (o *drawOptions) settings(workDir, redact string) map[string]string {
	s := map[string]string{}
	add := func(name, value string) {
		if value != "" {
			s[name] = value
		}
	}
	yes := func(name string, on bool) {
		if on {
			s[name] = "true"
		}
	}
	recorded := func(file string) string {
		if name := o.found[file]; name != "" {
			return name // as before, wherever it was found
		}
		return engine.RecordedFile(file, workDir)
	}
	switch {
	case o.detail != "" && o.detail != engine.DefaultDetail:
		add("detail", o.detail)
	case o.simplified:
		add("detail", "standard")
	}
	yes("no-timestamp", o.noTimestamp)
	add("group-by", o.groupBy)
	add("annotate", recorded(o.annotate))
	profile, corrections := engine.CorrectionChoices(os.Environ(), o.compat, o.corrections)
	if !strings.EqualFold(profile, "default") {
		add("compat", profile)
	}
	add("correction", strings.Join(corrections, ","))
	if redact != engine.RedactStandard {
		add("redact", redact) // or an update would show what this file does not
	}
	yes("changes", o.changes)
	if o.drift {
		yes("drift", true)
		add("state", recorded(o.state))
	}
	add("cost", recorded(o.cost))
	add("marks", o.marks)
	return s
}

// reuse sets the flags that a file remembers and the command line does not give,
// and returns them as text.
func (u *updateFlags) reuse(cmd *cobra.Command, settings map[string]string) ([]string, error) {
	flags := cmd.Flags()
	given := map[string]bool{} // now, as Set counts as a change
	for name := range settings {
		given[name] = flags.Changed(name)
	}
	changed := func(names ...string) bool { return slices.ContainsFunc(names, flags.Changed) }
	names, detail, facts := changed("use-tf-names", "use-resource-names"), changed("detail", "simplified"), changed("changes", "drift", "cost")
	compat := changed("compat") || engine.HasCorrectionVariables(os.Environ())
	var used []string
	for _, name := range []string{
		"title", "detail", "use-tf-names", "use-resource-names", "fontsize", "iconsize", "layout", "no-timestamp", "group-by",
		"annotate", "compat", "correction", "redact", "changes", "drift", "state", "cost", "marks",
	} {
		value, ok := settings[name]
		if !ok || given[name] {
			continue
		}
		var replaced, file bool
		switch name {
		case "use-tf-names", "use-resource-names":
			replaced = names
		case "detail":
			replaced = detail
		case "compat", "correction":
			replaced = compat
		case "changes", "drift", "marks":
			replaced = facts
		case "state", "cost":
			replaced, file = facts, true
		case "annotate":
			file = true
		}
		if replaced {
			continue
		}
		if file {
			path, ok := u.find(value)
			if !ok {
				return nil, &usageError{fmt.Errorf("%s was drawn with --%s %s, and there is no such file in this folder or beside the diagram; "+
					"give --%s with the file, or --ignore-settings to draw without what %s remembers", u.update, name, value, name, u.update)}
			}
			if u.found == nil {
				u.found = map[string]string{}
			}
			u.found[path], value = value, path
		}
		values := []string{value}
		if name == "correction" {
			values = strings.Split(value, ",")
		}
		for _, v := range values {
			if err := flags.Set(name, v); err != nil {
				return nil, &usageError{fmt.Errorf("%s remembers --%s %q, which is not valid; use --ignore-settings: %w", u.update, name, v, err)}
			}
			text := "--" + name
			if v != "true" {
				text += " " + quoted(v)
			}
			used = append(used, text)
		}
	}
	return used, nil
}

// find returns the path of a remembered file: in the working directory, or else
// beside the diagram. The name comes from the diagram, which somebody else may have
// made: it cannot lead out of these folders.
func (u *updateFlags) find(name string) (path string, ok bool) {
	local := filepath.FromSlash(name)
	if strings.HasPrefix(name, engine.ElsewhereFile) || !filepath.IsLocal(local) {
		return "", false
	}
	for _, path := range []string{local, filepath.Join(filepath.Dir(u.update), local)} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() { //nolint:gosec // see above
			return path, true
		}
	}
	return "", false
}

func quoted(s string) string {
	if strings.ContainsAny(s, " \t\n\"'") {
		return fmt.Sprintf("%q", s)
	}
	return s
}

// prepareUpdate finds and reads the file to update, before any work is done, and
// takes over the settings that it remembers.
func (o *drawOptions) prepareUpdate(cmd *cobra.Command) (*engine.DrawIOOptions, error) {
	u := &o.updateFlags
	if u.updateExisting && u.update == "" && slices.Contains(o.formats, "drawio") {
		if o.namedFormat() == "" {
			return nil, &usageError{errors.New("--update-existing requires --outfile with the ending of a format, such as docs/architecture.drawio")}
		}
		if name := o.file(nil, "drawio"); exists(name) {
			u.update = name
		}
	}
	if u.update == "" {
		if !u.updateExisting && (u.keepRemoved || u.restoreDeleted || u.force || u.ignoreSettings) {
			return nil, &usageError{errors.New("--keep-removed, --restore-deleted, --update-force and --ignore-settings require --update")}
		}
		return &engine.DrawIOOptions{}, nil
	}
	if !slices.Contains(o.formats, "drawio") {
		return nil, &usageError{errors.New("--update requires drawio among --format")}
	}
	data, err := os.ReadFile(u.update)
	if err != nil {
		return nil, fmt.Errorf("read the file to update: %w", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%s is empty", u.update)
	}
	settings, err := engine.DrawIOSettings(data)
	if err != nil {
		err = fmt.Errorf("%s cannot be updated: %w", u.update, err)
		if other := (*engine.NotDrawIOError)(nil); errors.As(err, &other) {
			return nil, &usageError{err}
		}
		return nil, err
	}
	if !u.ignoreSettings {
		used, err := u.reuse(cmd, settings)
		if err != nil {
			return nil, err
		}
		if len(used) > 0 {
			(&console{w: cmd.ErrOrStderr()}).note(u.update + " remembers these settings, and they are used: " + strings.Join(used, " "))
		}
	}
	return &engine.DrawIOOptions{Existing: data, KeepRemoved: u.keepRemoved, RestoreDeleted: u.restoreDeleted, Force: u.force}, nil
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}
