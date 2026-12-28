package azurehandlers_test

import (
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	azurehandlers "github.com/0xnyn/gocasso/internal/enrich/steps/handlers/azure"
)

const goldenCases = 3

func registry(t testing.TB) handlers.Registry {
	t.Helper()
	reg := handlers.NewRegistry()
	azurehandlers.Register(reg)
	if err := reg.Validate("azure"); err != nil {
		t.Fatal(err)
	}
	return reg
}

// checkProvider checks the Azure cases of a report. Those of other providers must not
// have run: they are pending until their functions are registered, and shown as
// skipped.
func checkProvider(t *testing.T, r paritytest.Report) {
	t.Helper()
	passed, strict, total := r.Count("azure")
	active := 0
	for _, c := range r.Results {
		if c.Provider == "azure" && c.Active {
			active++
		}
		t.Run(c.Case, func(t *testing.T) {
			if c.Provider != "azure" {
				if c.Status != paritytest.NotImplemented {
					t.Errorf("status %s without registered functions", c.Status)
				}
				t.Skip("pending: no functions registered for " + c.Provider)
			}
			for _, note := range c.Notes {
				t.Log(note)
			}
			if c.Status != paritytest.Pass {
				t.Fatal(c.Explain())
			}
			if len(c.Diff.Order) > 0 {
				t.Errorf("another order in %v", c.Diff.Order)
			}
		})
	}
	t.Logf("%s: azure %d/%d, same order %d, reference acts in %d; %d cases of other providers pending",
		r.Title, passed, total, strict, active, len(r.Results)-total)
	if total != goldenCases {
		t.Errorf("%d Azure cases, want %d", total, goldenCases)
	}
	if want := []string{"aws", "azure", "gcp"}; !slices.Equal(r.Providers(), want) {
		t.Errorf("cases of %v, want %v", r.Providers(), want)
	}
}

func TestStepParity(t *testing.T) {
	t.Parallel()
	special, handle, match := handlers.NewSteps(registry(t))
	for name, step := range map[string]enrich.Step{
		"handle_special_cases": special, "handle_special_resources": handle, "match_resources": match,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, err := paritytest.RunStep(t.Context(), name, paritytest.WithStep(step))
			if err != nil {
				t.Fatal(err)
			}
			checkProvider(t, r)
		})
	}
}
