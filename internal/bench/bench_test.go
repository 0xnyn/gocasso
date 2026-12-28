package bench_test

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/bench"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/explain"
)

type input struct {
	name string
	load func() (*enrich.State, error)
}

func inputs(tb testing.TB) []input {
	tb.Helper()
	var out []input
	cases, err := paritytest.Cases()
	if err != nil {
		tb.Fatal(err)
	}
	for _, c := range cases {
		if c.Name == "aws/wordpress" || c.Name == "aws/nested-modules" {
			out = append(out, input{c.Name[len("aws/"):], func() (*enrich.State, error) { return c.Input(false) }})
		}
	}
	for _, n := range []int{500, 1000, 2000, 5000} {
		out = append(out, input{fmt.Sprint(n), func() (*enrich.State, error) { return bench.Synthetic(n) }})
	}
	return out
}

func load(tb testing.TB, in input) (*enrich.State, enrich.Env) {
	tb.Helper()
	if in.name == "5000" && os.Getenv("GOCASSO_BENCH_LARGE") == "" {
		tb.Skip("needs GOCASSO_BENCH_LARGE=1")
	}
	st, err := in.load()
	if err != nil {
		tb.Fatal(err)
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		tb.Fatal(err)
	}
	env.Options.MaxNodes = 0
	return st, env
}

// BenchmarkPipeline runs all steps and reports the milliseconds of each that
// takes more than a hundredth of the whole.
func BenchmarkPipeline(b *testing.B) {
	for _, in := range inputs(b) {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			steps := pipeline.Steps()
			spent := make([]time.Duration, len(steps))
			before, after := 0, 0
			for range b.N {
				b.StopTimer()
				st, env := load(b, in)
				before = st.Graph.Len()
				b.StartTimer()
				for i, s := range steps {
					start := time.Now()
					if err := s.Apply(b.Context(), st, env); err != nil {
						b.Fatal(err)
					}
					spent[i] += time.Since(start)
				}
				pipeline.Finish(st)
				after = st.Graph.Len()
			}
			for i, s := range steps {
				if spent[i]*100 > b.Elapsed() {
					b.ReportMetric(float64(spent[i].Microseconds())/1000/float64(b.N), fmt.Sprintf("ms-step%02d", s.Number))
				}
			}
			b.ReportMetric(float64(before), "nodes-in")
			b.ReportMetric(float64(after), "nodes-out")
		})
	}
}

// BenchmarkExplain is BenchmarkPipeline with a record of what happens.
func BenchmarkExplain(b *testing.B) {
	for _, in := range inputs(b) {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				b.StopTimer()
				st, env := load(b, in)
				b.StartTimer()
				if _, err := explain.Trace(b.Context(), st, env); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestBudget is the part of the budget that a test can hold: the memory that the
// pipeline asks for, which is the same on every machine, and a time so generous
// that only another order of growth exceeds it.
func TestBudget(t *testing.T) {
	if slower > 1 {
		t.Skip("the race detector allocates memory of its own")
	}
	const resources, maxBytes, maxTime = 500, 150 << 20, time.Minute
	st, err := bench.Synthetic(resources)
	if err != nil {
		t.Fatal(err)
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	if err := pipeline.Run(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	got := after.TotalAlloc - before.TotalAlloc
	t.Logf("%d resources: %d MB in %s", resources, got>>20, elapsed.Round(time.Millisecond))
	if got > maxBytes {
		t.Errorf("the pipeline allocates %d MB for %d resources; the budget is %d MB", got>>20, resources, maxBytes>>20)
	}
	if elapsed > maxTime {
		t.Errorf("the pipeline takes %s for %d resources; the budget is %s", elapsed, resources, maxTime)
	}
}
