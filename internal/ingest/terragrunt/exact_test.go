package terragrunt

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// The output of Terragrunt 1.2.4 for testdata/terraform/units/live/compute, with
// a dependency outside of the folder.
func TestParseFound(t *testing.T) {
	drive := ""
	if runtime.GOOS == "windows" {
		drive = "C:"
	}
	at := func(path string) string { return filepath.FromSlash(drive + path) }
	found, err := parseFound([]byte(`[
  {"type": "unit", "path": "app", "include": {"root": "../root.hcl"}, "dependencies": ["../network", "`+drive+`/abs/x"]},
  {"type": "stack", "path": "s"},
  {"type": "unit", "path": "b"}
]`), at("/r/compute"))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 || found[0].Dir != at("/r/compute/app") || !slices.Equal(found[0].Dependencies, []string{at("/r/network"), at("/abs/x")}) || found[1].Dependencies != nil {
		t.Error(found)
	}
	if _, err := parseFound([]byte("ERROR"), "/r"); err == nil {
		t.Error("no error")
	}
}

func TestLacksOutputs(t *testing.T) {
	for text, want := range map[string]bool{
		"x is a dependency of y but detected no outputs. Either ...": true,
		"Unsupported attribute; dependency.vpc.outputs is object":    true,
		"No value for required variable":                             false,
	} {
		if got := LacksOutputs(fmt.Errorf("unit: %w", &Error{Message: text})); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	if LacksOutputs(errors.New("detected no outputs")) {
		t.Error("another error")
	}
}
