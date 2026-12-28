package engine_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
)

// An engine that is not in this program is named with the tag it takes.
func TestLayouts(t *testing.T) {
	t.Parallel()
	names := engine.Layouts()
	if names[0] != engine.DefaultLayout || !slices.Contains(names, "dot") {
		t.Errorf("layouts %q", names)
	}
	for _, name := range append(names, "") {
		if err := engine.CheckChoices([]string{"svg"}, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, tag := range map[string]string{"elk": "elk", "graphviz": "graphvizwasm"} {
		err := engine.CheckChoices([]string{"svg"}, name)
		if slices.Contains(names, name) {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "go build -tags "+tag) {
			t.Errorf("%s: error %v", name, err)
		}
	}
	if err := engine.CheckChoices([]string{"svg"}, "neato"); err == nil || !strings.Contains(err.Error(), "unknown layout engine") {
		t.Errorf("error %v", err)
	}
}
