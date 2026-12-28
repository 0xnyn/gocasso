//go:build unix

package mcpserver

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeEngine stands in for Terraform: it writes down how it was called, and
// answers with a recorded plan. With the file hang in its folder, plan starts a
// child, as Terraform starts providers, and never ends.
const fakeEngine = `#!/bin/sh
echo "$*" >> '%[1]s/calls'
env > "%[1]s/env-$1"
case "$1" in
  *version) echo 'Terraform v1.17.3' ;;
  plan)
    if [ -e '%[1]s/hang' ]; then
      sleep 600 &
      echo $! > '%[1]s/child.new'; mv '%[1]s/child.new' '%[1]s/child'
      wait
    fi
    while [ $# -gt 0 ]; do
      case "$1" in -out=*) echo plan > "${1#-out=}" ;; -out) echo plan > "$2" ;; esac
      shift
    done ;;
  show) cat '%[1]s/plan.json' ;;
  graph) cat '%[1]s/graph.dot' ;;
esac
`

// withEngine makes a server whose PATH leads to the stand-in, and no credentials
// or real engine. It returns the folder of the stand-in.
func withEngine(t *testing.T, change func(*Config)) (*Server, string) {
	t.Helper()
	bin := t.TempDir()
	script := fmt.Sprintf(fakeEngine, bin)
	planned := func(kind, name string) string {
		return fmt.Sprintf(`{"address": "%[1]s.%[2]s", "mode": "managed", "type": %[1]q, "name": %[2]q,`+
			`"change": {"actions": ["create"], "after": {}, "after_unknown": {}}}`, kind, name)
	}
	must(t, os.WriteFile(filepath.Join(bin, "plan.json"), []byte(`{"format_version": "1.2", "resource_changes": [`+
		planned("aws_sns_topic", "news")+","+planned("aws_sqs_queue", "inbox")+`]}`), 0o600))
	must(t, os.WriteFile(filepath.Join(bin, "graph.dot"), []byte(`digraph {
	compound = "true"
	newrank = "true"
	subgraph "root" {
		"[root] aws_sns_topic.news (expand)" [label = "aws_sns_topic.news", shape = "box"]
		"[root] aws_sqs_queue.inbox (expand)" [label = "aws_sqs_queue.inbox", shape = "box"]
		"[root] aws_sns_topic.news (expand)" -> "[root] aws_sqs_queue.inbox (expand)"
	}
}
`), 0o600))
	must(t, os.WriteFile(filepath.Join(bin, "terraform"), []byte(script), 0o700)) //nolint:gosec // it has to be executable
	home := t.TempDir()
	s := newServer(t, func(c *Config) {
		c.LaunchDir = t.TempDir()
		c.Environ = []string{
			"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home, "XDG_CACHE_HOME=" + home, "TMPDIR=" + os.TempDir(), "SOURCE_DATE_EPOCH=0",
			"TF_VAR_region=eu-west-1", "AWS_PROFILE=the-users-own",
		}
		if change != nil {
			change(c)
		}
	})
	must(t, os.Mkdir(filepath.Join(s.cfg.LaunchDir, "infra"), 0o700))
	must(t, os.WriteFile(filepath.Join(s.cfg.LaunchDir, "infra", "main.tf"), []byte(`resource "aws_sns_topic" "news" {
  display_name = aws_sqs_queue.inbox.name
}
resource "aws_sqs_queue" "inbox" {
}
`), 0o600))
	must(t, os.WriteFile(filepath.Join(s.cfg.LaunchDir, "prod.tfvars"), nil, 0o600))
	return s, bin
}

// Every Terraform argument of the three tools reaches the engine, and so does
// the user's environment.
func TestTerraformArgumentsReachTheEngine(t *testing.T) {
	t.Parallel()
	s, bin := withEngine(t, nil)
	c := connect(t, s, true, nil)
	for _, tool := range []string{"generate_architecture_graph", "generate_diagram", "generate_interactive_html"} {
		_ = os.Remove(filepath.Join(bin, "calls"))
		args := fields{"source": "./infra", "varfile": []string{"prod.tfvars"}, "workspace": "staging", "upgrade": true}
		if res := call(t, c, tool, args); res.IsError {
			t.Errorf("%s: %s", tool, textIn(t, res))
			continue
		}
		calls := strings.Split(fileText(t, filepath.Join(bin, "calls")), "\n")
		for command, part := range map[string]string{
			"init": "-upgrade", "workspace": "staging", "plan": filepath.Join(s.cfg.LaunchDir, "prod.tfvars"),
		} {
			if !slices.ContainsFunc(calls, func(l string) bool { return strings.HasPrefix(l, command+" ") && strings.Contains(l, part) }) {
				t.Errorf("%s: no %s with %s in %q", tool, command, part, calls)
			}
		}
		env := fileText(t, filepath.Join(bin, "env-plan"))
		for _, entry := range []string{"TF_VAR_region=eu-west-1\n", "AWS_PROFILE=the-users-own\n"} {
			if !strings.Contains(env, entry) {
				t.Errorf("%s: the engine does not get %q", tool, entry)
			}
		}
	}
	// Placeholder credentials take the place of the user's, and the user is told.
	d := decode[diagram](t, call(t, c, "generate_diagram", fields{"source": "infra", "mockcreds": true, "preview": false}))
	if !strings.Contains(d.NextStep, "placeholder credentials") {
		t.Errorf("next_step = %q", d.NextStep)
	}
	if env := fileText(t, filepath.Join(bin, "env-plan")); strings.Contains(env, "the-users-own") {
		t.Error("mockcreds leaves the user's credentials in place")
	}
	if got := entries(t, filepath.Join(s.cfg.LaunchDir, "infra")); !slices.Equal(got, []string{"main.tf"}) {
		t.Errorf("the source folder has %v", got)
	}
}

// KW-65: when a call is cancelled or its time is up, the engine ends with it,
// and so do the processes that the engine started.
func TestEngineEndsWithTheCall(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"cancelled", "time limit"} {
		s, bin := withEngine(t, func(c *Config) {
			if how == "time limit" {
				c.Timeout = 2 * time.Second
			}
		})
		must(t, os.WriteFile(filepath.Join(bin, "hang"), nil, 0o600))
		c := connect(t, s, false, nil)
		ctx, cancel := context.WithCancel(t.Context())
		type answer struct {
			res *mcp.CallToolResult
			err error
		}
		done := make(chan answer, 1)
		go func() {
			res, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "generate_diagram", Arguments: fields{"source": "infra"}})
			done <- answer{res, err}
		}()
		wait(t, "the engine to start", func() bool { _, err := os.Stat(filepath.Join(bin, "child")); return err == nil })
		child, err := strconv.Atoi(strings.TrimSpace(fileText(t, filepath.Join(bin, "child"))))
		must(t, err)
		if how == "cancelled" {
			cancel()
			if a := <-done; a.err == nil {
				t.Errorf("a cancelled call returned %+v", a.res)
			}
		} else {
			a := <-done
			must(t, a.err)
			wantError(t, a.res, "stopped after the time limit of 2s")
		}
		cancel()
		wait(t, how+": the engine's child to end", func() bool { return ended(child) })
		wait(t, how+": the place to be free", func() bool { return len(s.running) == 0 })
		if got := entries(t, s.OutputDir()); len(got) > 0 {
			t.Errorf("%s: files are left: %v", how, got)
		}
	}
}

// ended reports whether a process is gone, or waits only to be reaped, which in a
// container can be for ever: ps shows it as Z.
func ended(p int) bool {
	if syscall.Kill(p, 0) != nil {
		return true
	}
	state, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(p)).Output() //nolint:gosec // our child
	return err == nil && strings.HasPrefix(strings.TrimSpace(string(state)), "Z")
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("waited in vain for %s", what)
}
