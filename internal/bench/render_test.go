package bench_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/bench"
	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
)

// BenchmarkRender draws the finished graph as SVG with each layout engine that is in
// this program, for
// at most three minutes each.
func BenchmarkRender(b *testing.B) {
	for _, layout := range slices.DeleteFunc(engine.Layouts(), func(name string) bool { return name == "dot" }) {
		for _, in := range inputs(b) {
			b.Run(layout+"/"+in.name, func(b *testing.B) {
				st, env := load(b, in)
				if err := pipeline.Run(b.Context(), st, env); err != nil {
					b.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(b.Context(), 3*time.Minute)
				defer cancel()
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					if _, err := engine.Render(ctx, st, engine.RenderOptions{Formats: []string{"svg"}, Layout: layout}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// BenchmarkDense draws graphs in which everything is linked to everything, for at
// most a minute each: 400, 900 and 1,600 lines.
func BenchmarkDense(b *testing.B) {
	for _, n := range []int{20, 30, 40} {
		b.Run(fmt.Sprint(n*n), func(b *testing.B) {
			ctx, cancel := context.WithTimeout(b.Context(), time.Minute)
			defer cancel()
			st := bench.Dense(n)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := engine.Render(ctx, st, engine.RenderOptions{Formats: []string{"svg"}}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestDeadline draws graphs that would take minutes. They end in time with a picture
// and a warning, and at once if the user stops them.
func TestDeadline(t *testing.T) {
	t.Parallel()
	for _, n := range []int{60, 100} { // 3,600 and 10,000 lines
		if n == 100 && slower > 1 {
			continue // with the race detector a small machine does not write so many in time
		}
		t.Run(fmt.Sprint(n*n), func(t *testing.T) {
			limit := slower * 4 * time.Second // the file of 10,000 lines needs one of them on a slow machine
			if os.Getenv("CI") != "" {
				limit *= 4 // the runners of GitHub are slower still, and not always as fast
			}
			var said []string
			start := time.Now()
			r, err := engine.Render(t.Context(), bench.Dense(n), engine.RenderOptions{
				Formats: []string{"svg", "drawio"}, Timeout: limit, Warn: func(m string) { said = append(said, m) },
			})
			spent := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d lines in %s", n*n, spent.Round(time.Millisecond))
			if spent > limit+slower*time.Second { // for a slow machine
				t.Errorf("drawing took %s with a limit of %s", spent, limit)
			}
			if !r.Geometry.Hurried || len(said) != 1 || !strings.Contains(said[0], "time limit") {
				t.Errorf("messages %q", said)
			}
			for _, x := range r.Geometry.Routes {
				if len(x.Points) < 2 {
					t.Fatal("a line is missing")
				}
			}
			if len(r.Files["svg"]) == 0 || len(r.Files["drawio"]) == 0 {
				t.Error("a file is empty")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	if _, err := engine.Render(ctx, bench.Dense(60), engine.RenderOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled drawing gives %v", err)
	}
	if spent := time.Since(start); spent > slower*2*time.Second {
		t.Errorf("stopping took %s", spent)
	}
}
