//go:build hosttest

package mcpserver

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestInReferenceHost shows the view in the reference host of the MCP Apps
// project, in a headless Chrome, and uses its buttons. The host speaks HTTP, so
// this serves the tools on a loopback port; gocasso itself never does.
//
// HOST_DIR is a built copy of examples/basic-host of the ext-apps repository, in
// a path without folders that start with a dot, and NODE_TOOLS a folder with
// playwright-core and tsx installed. SHOTS is a folder for pictures. See
// project/spikes/S9-mcp-view.md, section 8. Run with
//
//	HOST_DIR=... NODE_TOOLS=... SHOTS=... go test -tags hosttest -run TestInReferenceHost -v ./internal/mcpserver
func TestInReferenceHost(t *testing.T) {
	host, tools := os.Getenv("HOST_DIR"), os.Getenv("NODE_TOOLS")
	if host == "" || tools == "" {
		t.Skip("HOST_DIR and NODE_TOOLS are not set")
	}
	d := &desk{}
	s := newServer(t, func(c *Config) { c.Opener = d })
	m := s.protocol()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return m }, nil)
	const origin = "http://localhost:8080"
	web := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && o != origin {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, Mcp-Protocol-Version")
		if r.Method != http.MethodOptions {
			handler.ServeHTTP(w, r)
		}
	})}
	listener, err := net.Listen("tcp", "127.0.0.1:3001")
	must(t, err)
	go func() { _ = web.Serve(listener) }()
	defer web.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	pages := exec.CommandContext(ctx, "node", "--import", filepath.Join(tools, "node_modules", "tsx", "dist", "loader.mjs"), "serve.ts") //nolint:gosec // a test
	pages.Dir = host
	pages.Stderr = t.Output()
	must(t, pages.Start())
	defer func() { _ = pages.Process.Kill(); _ = pages.Wait() }()
	for range 100 {
		if c, err := net.Dial("tcp", "localhost:8081"); err == nil {
			_ = c.Close()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	browser := exec.CommandContext(ctx, "node", absolute(t, "../../testdata/mcp/basic-host.mjs")) //nolint:gosec // a test
	out, err := browser.CombinedOutput()
	t.Logf("%s\nopened: %q", out, d.opened)
	if err != nil {
		t.Error(err)
	}
}
