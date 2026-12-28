package mcpserver

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
)

// 107 in project/qa/ACCEPTANCE-2.md: a hostile graph fails its call in a short time
// and with little memory, and the server goes on.
func TestHostileGraphs(t *testing.T) {
	s := newServer(t, nil)
	c := connect(t, s, false, nil)
	nested, wide, dense := fields{}, fields{}, fields{}
	for i := range 9000 {
		nested[fmt.Sprintf("aws_group.g%d", i)] = []string{fmt.Sprintf("aws_group.g%d", i+1)}
	}
	for i := range 10001 {
		wide[fmt.Sprintf("aws_instance.i%d", i)] = []string{}
	}
	var targets []string
	for i := range 400 {
		targets = append(targets, fmt.Sprintf("aws_instance.i%d", i))
	}
	for i := range 300 {
		dense[fmt.Sprintf("aws_instance.i%d", i)] = targets
	}
	for _, hostile := range []struct {
		graph fields
		want  string
	}{
		{nested, graph.MaxDepthSetting},
		{wide, graph.MaxNodesSetting},
		{dense, graph.MaxEdgesSetting},
		{fields{"aws_instance." + strings.Repeat("a", 5000): []string{}}, graph.MaxAddressSetting},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		res := call(t, c, "render_graph", fields{"graph": hostile.graph})
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		wantError(t, res, "set "+hostile.want)
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 200 || took > 5*time.Second {
			t.Errorf("%s: %d MB in %v", hostile.want, mb, took)
		}
	}
	if res := call(t, c, "render_graph", fields{"graph": small()}); res.IsError {
		t.Errorf("the server does not go on: %s", textIn(t, res))
	}
}

// The limits are those of the server's environment.
func TestLimitsOfTheEnvironment(t *testing.T) {
	t.Parallel()
	s := newServer(t, func(cfg *Config) { cfg.Environ = append(cfg.Environ, "GOCASSO_MAX_NODES=1") })
	wantError(t, call(t, connect(t, s, false, nil), "render_graph", fields{"graph": small()}), "over the limit of 1; set GOCASSO_MAX_NODES")
}

// 116: a node that a graph has twice, as an object and as a text.
func TestRepeatedNodeInArguments(t *testing.T) {
	t.Parallel()
	const twice = `{"aws_vpc.a":["aws_instance.x"],"aws_vpc.a":["aws_instance.y"]}`
	c := connect(t, newServer(t, nil), false, nil)
	for _, arguments := range []any{rawJSON(`{"graph":` + twice + `}`), fields{"graph": twice}} {
		wantError(t, call(t, c, "render_graph", arguments), "aws_vpc.a is there more than once")
	}
}

// rawJSON is sent as it is.
type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }

// 101: a repository in a folder can be named with the folder in it and a ref.
func TestRepositoryPaths(t *testing.T) {
	t.Parallel()
	r := resolver{launch: t.TempDir(), home: "/h"}
	srv := "/srv/infra.git"
	if runtime.GOOS == "windows" {
		srv = "C:" + srv // without a drive a path is relative there
	}
	for name, want := range map[string]string{
		"repos/infra.git//app?ref=v1": filepath.Join(r.launch, "repos/infra.git") + "//app?ref=v1",
		srv + "//app":                 filepath.Clean(srv) + "//app",
		"git::file:///srv/x.git//a":   "git::file:///srv/x.git//a",
		"https://git.corp.dev/a//b":   "https://git.corp.dev/a//b",
		"infra/app":                   filepath.Join(r.launch, "infra/app"),
	} {
		if got := r.source(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}
