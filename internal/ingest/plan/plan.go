package plan

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Reason says why a file is not a usable plan.
type Reason string

// The reasons of an [Error].
const (
	NotJSON     Reason = "not JSON"
	Binary      Reason = "binary plan"
	NotAPlan    Reason = "not a plan"
	NoResources Reason = "no resources"
	BadInput    Reason = "bad input" // a wrong combination of options
	Missing     Reason = "missing file"
)

// Error is a problem with a plan file or the options around it. The text is
// the reference's.
type Error struct {
	Reason  Reason
	Message string
	Err     error // the cause, if any
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

// Redactor removes sensitive values from a plan, or from a tfdata dict that has
// one, before it is written to a file. The one that is used is
// overlay.DumpRedactor, which the engine passes on.
type Redactor interface {
	Redact(data *graph.Dict) *graph.Dict
}

// Decode reads the output of "terraform show -json" without checking it.
func Decode(data []byte) (*graph.Dict, error) {
	v, err := graph.DecodeJSON(graph.UTF8(data))
	if err != nil {
		return nil, fmt.Errorf("plan: %w", err)
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		return nil, errors.New("plan: not a JSON object")
	}
	return d, nil
}

// LoadFile is validate_planfile: it reads and checks the file of --planfile.
// engine is the name of the binary to mention, "terraform" or "tofu". Warnings
// go to warn, which may be nil.
//
// Differs from upstream: that opens the file as text, so a real binary plan,
// which is a zip archive, ends in a UnicodeDecodeError before its own check for
// one. Here such a file gets the message that was meant for it.
func LoadFile(path, engine string, warn func(string)) (*graph.Dict, error) {
	return LoadFileWithin(graph.Limits{}, path, engine, warn)
}

// LoadFileWithin is LoadFile for a file that is not larger than the limits say.
func LoadFileWithin(limits graph.Limits, path, engine string, warn func(string)) (*graph.Dict, error) {
	data, err := limits.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &Error{Missing, "Plan file not found: " + path, err}
	}
	if err != nil {
		if over := (*graph.LimitError)(nil); errors.As(err, &over) {
			return nil, err
		}
		return nil, fmt.Errorf("read plan file: %w", err)
	}
	return Load(data, engine, warn)
}

// Load is LoadFile for the content of a file.
//
// Differs from upstream: the text may have a byte order mark or be UTF-16, as
// "terraform show -json tfplan.bin > plan.json" writes it in Windows PowerShell.
func Load(data []byte, engine string, warn func(string)) (*graph.Dict, error) {
	data = graph.UTF8(data)
	convert := engine + " show -json tfplan.bin > plan.json"
	if IsBinary(data) || !startsWithBrace(data) {
		return nil, &Error{Binary, "File is not valid JSON. If this is a binary .tfplan file, convert it with: " + convert, nil}
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		return nil, &Error{NotJSON, fmt.Sprintf("File is not valid JSON: %v", err), err}
	}
	d, ok := v.(*graph.Dict)
	if !ok || !d.Has("resource_changes") {
		return nil, &Error{NotAPlan, "Not a Terraform plan JSON. Missing 'resource_changes' key. Generate with: " + convert, nil}
	}
	changes, ok := d.Get("resource_changes").(*graph.List)
	if !ok {
		return nil, &Error{NotAPlan, "Not a Terraform plan JSON. 'resource_changes' is not a list.", nil}
	}
	if len(changes.Items) == 0 {
		return nil, &Error{NoResources, "No resources found in plan. The plan contains zero resource changes.", nil}
	}
	if version, _ := d.GetStr("format_version"); version != "" && !strings.HasPrefix(version, "1.") && warn != nil {
		warn(fmt.Sprintf("Unrecognized plan format version '%s'. Proceeding with best-effort processing.", version))
	}
	return d, nil
}

// IsBinary reports whether data is a plan as "plan -out" writes it, which is a
// zip archive, or something else that is no text.
func IsBinary(data []byte) bool {
	return bytes.HasPrefix(data, []byte("PK\x03\x04")) || !utf8.Valid(data)
}

// startsWithBrace is the reference's test: the first four characters, without
// white space around them, start with "{".
func startsWithBrace(data []byte) bool {
	first := []rune(string(data[:min(len(data), 4*utf8.UTFMax)]))
	return strings.HasPrefix(strings.TrimFunc(string(first[:min(len(first), 4)]), unicode.IsSpace), "{")
}

// CheckInputs is validate_pregenerated_inputs: which of --planfile, --graphfile
// and --source go together. Relative paths start from the working directory.
//
// Differs from upstream, which only calls it when there is a plan file, so that
// a lone --graphfile is ignored and Terraform runs.
func CheckInputs(planFile, graphFile, source string) error {
	bad := func(message string) error { return &Error{BadInput, message, nil} }
	switch {
	case planFile == "" && graphFile == "":
		return nil
	case planFile == "":
		return bad("--graphfile requires --planfile.")
	case graphFile == "", source == "", source == ".":
		return bad("--planfile requires --graphfile and --source.")
	case strings.HasSuffix(strings.ToLower(source), ".json"):
		return bad("--source must be a directory when using --planfile.")
	case !isFile(planFile):
		return &Error{Missing, "Plan file not found: " + planFile, nil}
	case !isFile(graphFile):
		return &Error{Missing, "Graph file not found: " + graphFile, nil}
	}
	return nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
