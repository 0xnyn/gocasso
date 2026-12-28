package engine_test

import (
	"os"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
)

func TestSettingsAreDocumented(t *testing.T) {
	t.Parallel()
	var docs strings.Builder
	for _, name := range []string{"reference/environment.md", "workflows/ai/suggestions.md"} {
		data, err := os.ReadFile("../../docs/" + name) //nolint:gosec // a fixed list
		if err != nil {
			t.Fatal(err)
		}
		docs.Write(data)
	}
	for _, s := range engine.Settings() {
		if !strings.Contains(docs.String(), "`"+s.Name+"`") {
			t.Errorf("%s is not in the docs", s.Name)
		}
	}
}
