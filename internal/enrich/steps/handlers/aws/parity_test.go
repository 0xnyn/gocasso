package awshandlers_test

import (
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	awshandlers "github.com/0xnyn/gocasso/internal/enrich/steps/handlers/aws"
)

const awsCases = 32

func registry(t testing.TB) handlers.Registry {
	t.Helper()
	reg := handlers.NewRegistry()
	awshandlers.Register(reg)
	if err := reg.Validate("aws"); err != nil {
		t.Fatal(err)
	}
	return reg
}

// checkAWS checks the AWS cases of a report. Those of other providers must not
// have run: they are pending until their functions are registered, and shown as
// skipped.
func checkAWS(t *testing.T, r paritytest.Report) {
	t.Helper()
	passed, strict, total := r.Count("aws")
	active := 0
	for _, c := range r.Results {
		if c.Provider == "aws" && c.Active {
			active++
		}
		t.Run(c.Case, func(t *testing.T) {
			if c.Provider != "aws" {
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
			// The region boxes of this case come out of a Python set, so their
			// order there changes with the hash seed
			if len(c.Diff.Order) > 0 && c.Case != "aws/s3-replication" {
				t.Errorf("another order in %v", c.Diff.Order)
			}
		})
	}
	t.Logf("%s: aws %d/%d, same order %d, reference acts in %d; %d cases of other providers pending",
		r.Title, passed, total, strict, active, len(r.Results)-total)
	if total != awsCases {
		t.Errorf("%d AWS cases, want %d", total, awsCases)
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
			checkAWS(t, r)
		})
	}
}
