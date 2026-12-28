package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// message is one line of the protocol.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int            `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

// peer talks to a running "gocasso mcp" as an app does: lines of JSON over
// pipes, without the SDK.
type peer struct {
	t      *testing.T
	in     io.WriteCloser
	lines  chan string
	stderr *bytes.Buffer
	cmd    *exec.Cmd
	id     int
}

// program runs this test binary as gocasso; see TestMain.
func program(dir string, env []string, args ...string) *exec.Cmd {
	self, err := os.Executable()
	if err != nil {
		panic(err)
	}
	cmd := exec.Command(self, args...) //nolint:gosec // a test
	cmd.Args[0] = "gocasso"
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SOURCE_DATE_EPOCH=0", "HOME="+filepath.Join(dir, "home"), "XDG_CACHE_HOME="+filepath.Join(dir, "home"),
		"LocalAppData="+filepath.Join(dir, "home"), "USERPROFILE="+filepath.Join(dir, "home"))
	cmd.Env = append(cmd.Env, env...)
	return cmd
}

func start(t *testing.T, dir string, env []string, args ...string) *peer {
	t.Helper()
	p := &peer{t: t, lines: make(chan string, 1000), stderr: &bytes.Buffer{}, cmd: program(dir, env, append([]string{"mcp"}, args...)...)}
	p.cmd.Stderr = p.stderr
	var err error
	if p.in, err = p.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.cmd.Process.Kill() })
	go func() {
		defer close(p.lines)
		scanner := bufio.NewScanner(out)
		scanner.Buffer(nil, 32<<20)
		for scanner.Scan() {
			p.lines <- scanner.Text()
		}
	}()
	return p
}

func (p *peer) send(line string) {
	p.t.Helper()
	if _, err := io.WriteString(p.in, line+"\n"); err != nil {
		p.t.Fatal(err)
	}
}

// next returns the next line of standard output, which must be of the protocol.
func (p *peer) next() message {
	p.t.Helper()
	select {
	case line, ok := <-p.lines:
		if !ok {
			_ = p.cmd.Wait()
			p.t.Fatalf("the server is gone; stderr:\n%s", p.stderr)
		}
		var m message
		if err := json.Unmarshal([]byte(line), &m); err != nil || m.JSONRPC != "2.0" {
			p.t.Fatalf("standard output has something else than the protocol: %q", line)
		}
		return m
	case <-time.After(time.Minute):
		p.t.Fatal("no answer")
	}
	return message{}
}

func (p *peer) request(method, params string) int {
	p.t.Helper()
	p.id++
	p.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, p.id, method, params))
	return p.id
}

// ask sends a request and returns the answer, and the notifications before it.
func (p *peer) ask(method, params string) (message, []message) {
	p.t.Helper()
	id := p.request(method, params)
	var notes []message
	for {
		m := p.next()
		if m.ID != nil && *m.ID == id {
			return m, notes
		}
		notes = append(notes, m)
	}
}

func (p *peer) initialize(capabilities string) message {
	p.t.Helper()
	m, _ := p.ask("initialize", `{"protocolVersion":"2025-11-25","capabilities":`+capabilities+`,"clientInfo":{"name":"test","version":"0"}}`)
	p.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return m
}

// stop closes standard input, as an app does, and waits for the end.
func (p *peer) stop() {
	p.t.Helper()
	_ = p.in.Close()
	for line := range p.lines {
		if !strings.HasPrefix(line, `{"jsonrpc":"2.0"`) {
			p.t.Errorf("standard output has something else than the protocol: %q", line)
		}
	}
	if err := p.cmd.Wait(); err != nil {
		p.t.Errorf("the server ended with %v; stderr:\n%s", err, p.stderr)
	}
}

type toolResult struct {
	Content []struct{ Type, Text, MimeType, Data string }
	IsError bool
}

type drawn struct {
	Path, Title, Display string
	Files                map[string]string
	Warnings             []string
}

func (p *peer) draw(m message) drawn {
	p.t.Helper()
	var res toolResult
	if err := json.Unmarshal(m.Result, &res); err != nil || len(res.Content) == 0 || res.IsError {
		p.t.Fatalf("result %s, error %s", m.Result, m.Error)
	}
	var d drawn
	if err := json.Unmarshal([]byte(res.Content[0].Text), &d); err != nil {
		p.t.Fatal(err)
	}
	return d
}

const viewCapabilities = `{"extensions":{"io.modelcontextprotocol/ui":{"mimeTypes":["text/html;profile=mcp-app"]}}}`

const flowGraph = `{"tv_aws_users.u":["aws_alb.web"],"aws_vpc.main":["aws_subnet.a"],"aws_subnet.a":["aws_alb.web","tv_aws_rds_postgres.db"],"aws_alb.web":["tv_aws_rds_postgres.db"]}`

const flowExtras = `"flows":{"2_read":{"description":"Second","steps":[{"resource":"aws_alb.web -> tv_aws_rds_postgres.db","detail":"Reads: \"all\""}]},` +
	`"1_open":{"steps":[{"resource":"tv_aws_users.u","detail":"Opens"}]}},` +
	`"edge_labels":{"tv_aws_users.u -> aws_alb.web":"HTTPS 443"},"attributes":{"aws_vpc.main":{"cidr_block":"10.0.0.0/16"}}`

// The files of render_graph are those of the draw command, byte for byte.
func TestMCPDrawsLikeTheCommand(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := start(t, dir, nil, "--output-dir", "mcp")
	p.initialize("{}")
	m, _ := p.ask("tools/call", `{"name":"render_graph","arguments":{"outfile":"web","title":"Orders","graph":`+flowGraph+`,`+flowExtras+`}}`)
	d := p.draw(m)
	p.stop()

	if len(d.Warnings) > 0 || filepath.Base(d.Files["annotations"]) != "web.annotations.yml" {
		t.Errorf("result = %+v", d)
	}
	source := filepath.Dir(d.Path)
	cli := t.TempDir()
	draw := program(source, nil, "draw", "--source", "web.tvg.json", "--annotate", "web.annotations.yml", "--format", "png,svg,drawio", "--outfile", filepath.Join(cli, "web"))
	if out, err := draw.CombinedOutput(); err != nil {
		t.Fatalf("draw: %v\n%s", err, out)
	}
	for _, name := range []string{"web.png", "web.svg", "web.drawio"} {
		a, err := os.ReadFile(filepath.Join(source, name)) //nolint:gosec // a test
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(cli, name)) //nolint:gosec // a test
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs: %d bytes from mcp, %d from draw", name, len(a), len(b))
		}
	}
	// And the graph is the one that was passed.
	saved, err := os.ReadFile(filepath.Join(source, "web.tvg.json")) //nolint:gosec // a test
	if err != nil {
		t.Fatal(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, saved); err != nil || compact.String() != flowGraph {
		t.Errorf("graph = %s, %v", &compact, err)
	}
}

func TestMCPOverStdio(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := start(t, dir, nil, "--output-dir", "out", "--transport", "stdio")
	if m := p.initialize(viewCapabilities); !strings.Contains(string(m.Result), `"io.modelcontextprotocol/ui":{}`) {
		t.Errorf("initialize = %s", m.Result)
	}
	m, _ := p.ask("tools/list", "{}")
	var list struct{ Tools []struct{ Name string } }
	if err := json.Unmarshal(m.Result, &list); err != nil || len(list.Tools) != 7 {
		t.Errorf("tools/list = %s, %v", m.Result, err)
	}
	m, _ = p.ask("resources/list", "{}")
	uri := regexp.MustCompile(`ui://gocasso/diagram-[0-9a-f]{12}\.html`).FindString(string(m.Result))
	m, _ = p.ask("resources/read", `{"uri":"`+uri+`"}`)
	if !strings.Contains(string(m.Result), "ui/initialize") {
		t.Errorf("resources/read of %q = %.200s", uri, m.Result)
	}

	// Progress, only for who asks.
	m, notes := p.ask("tools/call", `{"name":"render_graph","_meta":{"progressToken":"tok"},"arguments":{"graph":{"aws_sqs_queue.q":[]}}}`)
	if d := p.draw(m); !strings.Contains(d.Display, "is showing this diagram") {
		t.Errorf("display = %q", d.Display)
	}
	if len(notes) < 3 || notes[0].Method != "notifications/progress" || !strings.Contains(string(notes[0].Params), `"tok"`) {
		t.Errorf("%d notifications", len(notes))
	}

	// Calls that overlap: each answer is that of its own request.
	want := map[int]string{}
	for i := range 6 {
		title := fmt.Sprintf("Diagram %d", i)
		want[p.request("tools/call", fmt.Sprintf(`{"name":"render_graph","arguments":{"title":%q,"preview":false,"graph":{"aws_sqs_queue.q%d":[]}}}`, title, i))] = title
	}
	paths := map[string]bool{}
	for range want {
		m := p.next()
		d := p.draw(m)
		if m.ID == nil || d.Title != want[*m.ID] || paths[d.Path] {
			t.Errorf("answer %v = %+v", m.ID, d)
		}
		paths[d.Path] = true
		svg, err := os.ReadFile(d.Files["svg"])
		if err != nil || !bytes.Contains(svg, []byte(d.Title)) {
			t.Errorf("%s is not %q: %v", d.Files["svg"], d.Title, err)
		}
	}

	// A call that fails is answered, and the server goes on.
	m, _ = p.ask("tools/call", `{"name":"generate_diagram","arguments":{"source":"nope.json"}}`)
	if !strings.Contains(string(m.Result), `"isError":true`) {
		t.Errorf("result = %s", m.Result)
	}
	p.stop()
	if log := p.stderr.String(); !strings.Contains(log, "serving MCP on stdio") {
		t.Errorf("stderr = %q", log)
	}
}

// An app that goes away in the middle of a call does not leave a process behind.
func TestMCPEndsWithItsClient(t *testing.T) {
	t.Parallel()
	p := start(t, t.TempDir(), nil)
	p.initialize("{}")
	p.request("tools/call", `{"name":"render_graph","arguments":{"graph":`+flowGraph+`}}`)
	_ = p.in.Close()
	done := make(chan struct{})
	go func() {
		for range p.lines {
		}
		_ = p.cmd.Wait() // it may report the broken pipe
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatal("still running")
	}
}

func TestMCPCommandLine(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		env, args []string
		code      int
		want      string
	}{
		"transport": {nil, []string{"--transport", "sse"}, ExitUsage, "only stdio is supported"},
		"operand":   {nil, []string{"x"}, ExitUsage, "unknown command"},
		"file":      {nil, []string{"--output-dir", "file"}, ExitFailure, "not a directory"},
	} {
		var stdout, stderr bytes.Buffer
		cmd := program(dir, tt.env, append([]string{"mcp"}, tt.args...)...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		_ = cmd.Run()
		if cmd.ProcessState.ExitCode() != tt.code || !strings.Contains(stderr.String(), tt.want) || stdout.Len() > 0 {
			t.Errorf("%s: exit code %d, stdout %q, stderr:\n%s", name, cmd.ProcessState.ExitCode(), &stdout, &stderr)
		}
	}
}

func TestMCPOutputDir(t *testing.T) {
	t.Parallel()
	home := filepath.FromSlash("/home/me")
	documents := filepath.Join(home, "Documents", "gocasso")
	for name, tt := range map[string]struct {
		dir          string
		given        bool
		launch, user string
		want         string
	}{
		"given":                  {"./diagrams", true, home, home, "./diagrams"},
		"not given":              {"", false, home, home, ""},
		"empty setting":          {"", true, home, home, documents},
		"unexpanded setting":     {"${user_config.output_dir}", true, home, home, documents},
		"started in the root":    {"", false, string(filepath.Separator), home, documents},
		"root, but no home":      {"", false, string(filepath.Separator), "", ""},
		"given, started in root": {"x", true, string(filepath.Separator), home, "x"},
	} {
		if got := mcpOutputDir(tt.dir, tt.given, tt.launch, tt.user); got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// The skill uses only commands and flags that exist.
func TestSkillCommands(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../../assets/skill/gocasso-cloud-diagrams/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	flags := map[string][]string{}
	for _, cmd := range NewRootCommand().Commands() {
		flags[cmd.Name()] = regexp.MustCompile(`--[a-z-]+`).FindAllString(cmd.Flags().FlagUsages(), -1)
	}
	used := regexp.MustCompile("gocasso ([a-z]+)( [^`|\n]*)?").FindAllStringSubmatch(string(page), -1)
	seen := map[string]bool{}
	for _, m := range used {
		known, ok := flags[m[1]]
		if !ok {
			continue // prose, such as "gocasso draws"
		}
		seen[m[1]] = true
		for _, f := range regexp.MustCompile(`--[a-z-]+`).FindAllString(m[2], -1) {
			if !slices.Contains(known, f) && f != "--help" {
				t.Errorf("gocasso %s has no %s", m[1], f)
			}
		}
	}
	if want := []string{"draw", "graph", "html", "validate", "version"}; !slices.Equal(slices.Sorted(maps.Keys(seen)), want) {
		t.Errorf("commands in the skill: %v, want %v", slices.Sorted(maps.Keys(seen)), want)
	}
}
