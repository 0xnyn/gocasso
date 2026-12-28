package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/engine"
)

// Render keeps to RenderOptions.Timeout: a graph that would take minutes gives the
// best picture there is by then, and a warning. Without a limit there is none.
func TestRenderTimeout(t *testing.T) {
	t.Parallel()
	load := func(n int) *engine.State { // every one of n servers uses every one of n queues
		nodes := map[string][]string{}
		for i := range n {
			for k := range n {
				server, queue := fmt.Sprintf("aws_instance.s%d", i), fmt.Sprintf("aws_sqs_queue.q%d", k)
				nodes[server], nodes[queue] = append(nodes[server], queue), []string{}
			}
		}
		data, err := json.Marshal(nodes)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "dense.tvg.json")
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := engine.LoadGraph(file, engine.GraphOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	for _, tt := range []struct {
		n     int
		limit time.Duration
		late  bool
	}{{60, time.Second, true}, {3, time.Minute, false}, {3, 0, false}} {
		var said []string
		start := time.Now()
		r, err := engine.Render(t.Context(), load(tt.n), engine.RenderOptions{
			Formats: []string{"svg"}, Timeout: tt.limit, Warn: func(m string) { said = append(said, m) },
		})
		if err != nil {
			t.Fatalf("%d with %s: %v", tt.n, tt.limit, err)
		}
		if spent := time.Since(start); tt.late && spent > tt.limit+2*time.Second { // for a slow machine
			t.Errorf("%d with %s: took %s", tt.n, tt.limit, spent)
		}
		warned := strings.Contains(strings.Join(said, "\n"), "Layout simplified to meet the time limit")
		if warned != tt.late || r.Geometry.Hurried != tt.late {
			t.Errorf("%d with %s: hurried %t, messages %q", tt.n, tt.limit, r.Geometry.Hurried, said)
		}
		if len(r.Geometry.Routes) != tt.n*tt.n || len(r.Files["svg"]) == 0 {
			t.Errorf("%d with %s: %d lines, %d bytes", tt.n, tt.limit, len(r.Geometry.Routes), len(r.Files["svg"]))
		}
	}
}

// A file that is not finished in time is an error that names the format and the limit.
func TestRenderTimeoutOfFile(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "one.tvg.json")
	if err := os.WriteFile(file, []byte(`{"aws_instance.a": []}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := engine.LoadGraph(file, engine.GraphOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"png"}, Timeout: time.Nanosecond})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "the png file was not finished after 1ns") {
		t.Errorf("got %v", err)
	}
	if engine.Advice(err) == "" {
		t.Error("nothing says how to give it more time")
	}
}
