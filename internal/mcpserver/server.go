package mcpserver

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/version"
)

// Transport is the only way to talk to the server: over standard input and
// output, with no network.
const Transport = "stdio"

// maxRunning is how many diagrams are drawn at a time. Others wait: a drawing
// takes a processor and some hundred megabytes.
const maxRunning = 2

// Config is what a server needs from the process it runs in.
type Config struct {
	// LaunchDir is the directory that relative paths start from; absolute.
	LaunchDir string
	// OutputDir is where files are written. A relative one starts from
	// LaunchDir; "" is LaunchDir itself.
	OutputDir string
	// IndexDir is a folder of the user, outside the output folder, for the list
	// of files written. "" forgets the list when the server stops.
	IndexDir string
	// Home is the user's home folder, for paths that begin with ~; may be "".
	Home string
	// Environ is the environment, in the form of os.Environ.
	Environ []string
	// Timeout limits each call; 0 means no limit.
	Timeout time.Duration
	// Redact is the mode of hiding for all calls, one of engine.RedactModes; "" is what
	// Environ says. A call can only ask for a stricter one.
	Redact string
	// Opener shows files on the desktop.
	Opener Opener
	// Logger receives messages for whoever runs the server; nil discards them.
	// It must not write to the stream of the protocol.
	Logger *slog.Logger
}

// Server is an MCP server for one output folder.
type Server struct {
	cfg     Config
	paths   resolver
	store   *store
	view    view
	running chan struct{} // holds one entry per call that is drawing

	// Replaced by tests.
	formats   func() []string
	lookPath  func(string) (string, error)
	now       func() time.Time
	heartbeat time.Duration
}

// New makes a server and its output folder.
func New(cfg Config) (*Server, error) {
	if !filepath.IsAbs(cfg.LaunchDir) {
		return nil, errors.New("the launch directory must be absolute")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	redact, err := engine.ParseRedact(cfg.Redact)
	if err == nil && redact == "" {
		redact, err = engine.RedactFrom(cfg.Environ)
	}
	if err != nil {
		return nil, err
	}
	cfg.Redact = redact
	if cfg.Opener == nil {
		return nil, errors.New("an opener is needed")
	}
	paths := resolver{launch: filepath.Clean(cfg.LaunchDir), home: cfg.Home}
	dir := paths.file(cfg.OutputDir)
	if dir == "" {
		dir = paths.launch
	}
	st, err := newStore(dir, cfg.IndexDir, cfg.Logger)
	if err != nil {
		return nil, err
	}
	v, err := newView(version.Get().Version)
	if err != nil {
		return nil, err
	}
	return &Server{
		cfg: cfg, paths: paths, store: st, view: v,
		running: make(chan struct{}, maxRunning),
		formats: engine.Formats, lookPath: exec.LookPath, now: time.Now,
		heartbeat: 10 * time.Second,
	}, nil
}

// OutputDir returns the output folder, absolute and without symbolic links.
func (s *Server) OutputDir() string { return s.store.dir }

// Close releases the output folder.
func (s *Server) Close() error { return s.store.close() }

// Run serves until the client disconnects or ctx ends. Nothing but the protocol
// is written to out.
func (s *Server) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	shared := &lockedWriter{w: out}
	return s.protocol().Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(onlyMessages(in, shared)), Writer: nopCloser{shared}})
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

// protocol builds the MCP side: the tools and the view.
func (s *Server) protocol() *mcp.Server {
	caps := &mcp.ServerCapabilities{} // not nil, or the SDK announces logging
	caps.AddExtension(uiExtension, nil)
	m := mcp.NewServer(&mcp.Implementation{
		Name: "gocasso", Title: "gocasso", Version: version.Get().Version,
		WebsiteURL: "https://github.com/0xnyn/gocasso",
		Icons: []mcp.Icon{{
			Source:   "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(icon)),
			MIMEType: "image/svg+xml", Sizes: []string{"any"},
		}},
	}, &mcp.ServerOptions{
		Instructions: instructions,
		Capabilities: caps,
		Logger:       s.cfg.Logger,
	})
	m.AddReceivingMiddleware(s.surviving, tidyArguments)
	s.view.register(m)
	s.register(m)
	return m
}

const icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 22 22" fill="none" stroke="#1F6FB2" stroke-width="1.6">` +
	`<rect x="2" y="2" width="7" height="7" rx="1.5"/><rect x="13" y="13" width="7" height="7" rx="1.5"/><path d="M9 5.5h7.5V13"/></svg>`

// surviving turns a panic into a failure of the one request it comes from. The SDK
// runs each in a goroutine and does not recover, which would end the server.
func (s *Server) surviving(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (result mcp.Result, err error) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			what := method
			call, isCall := req.(*mcp.CallToolRequest)
			if isCall && call.Params != nil {
				what = call.Params.Name
			}
			result, err = nil, s.crashed(what, p)
			if isCall { // the model is to see it
				failed := &mcp.CallToolResult{}
				failed.SetError(err)
				result, err = failed, nil
			}
		}()
		return next(ctx, method, req)
	}
}

// crashed logs a panic and returns the error for it.
func (s *Server) crashed(what string, p any) error {
	s.cfg.Logger.Error("a call failed", "tool", what, "panic", p, "stack", string(debug.Stack()))
	return fmt.Errorf("internal error in gocasso: %v; please report it with the input at https://github.com/0xnyn/gocasso/issues", p)
}

// tidyArguments makes up for two habits of clients: null for an argument that is
// left out, and an object or list sent as a string of JSON. The order of keys is
// kept, because it is the order in which flows are numbered.
func tidyArguments(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if call, ok := req.(*mcp.CallToolRequest); ok && call.Params != nil {
			v, repeated, err := graph.DecodeJSONKeys(call.Params.Arguments)
			if d, ok := v.(*graph.Dict); ok && err == nil {
				repeated = slices.DeleteFunc(repeated, func(k graph.RepeatedKey) bool { return k.Object != "graph" })
				tidy := &graph.Dict{}
				for name, v := range d.All() {
					if v == nil {
						continue
					}
					if text, ok := v.(graph.Str); ok && structured(name) {
						if parsed, keys, err := graph.DecodeJSONKeys([]byte(text)); err == nil && parsed != nil {
							v = parsed
							if name == "graph" {
								repeated = append(repeated, keys...)
							}
						}
					}
					tidy.Set(name, v)
				}
				call.Params.Arguments = graph.EncodeJSON(tidy, graph.JSONFormat{Compact: true, Unicode: true})
				if len(repeated) > 0 {
					ctx = context.WithValue(ctx, repeatedKey{}, repeated)
				}
			}
		}
		return next(ctx, method, req)
	}
}

// repeatedKey is where a call's context has the nodes that its graph has more than
// once. The arguments that a tool gets have only the last of them.
type repeatedKey struct{}

func repeatedNodes(ctx context.Context) []graph.RepeatedKey {
	keys, _ := ctx.Value(repeatedKey{}).([]graph.RepeatedKey)
	return keys
}

// structured reports whether an argument is an object or a list.
func structured(name string) bool {
	return slices.Contains([]string{"graph", "flows", "edge_labels", "attributes", "varfile"}, name)
}

// decodeArguments returns the arguments of a call with their keys in order, or
// nil if they are no JSON object.
func decodeArguments(call *mcp.CallToolRequest) *graph.Dict {
	v, err := graph.DecodeJSON(call.Params.Arguments)
	if err != nil {
		return nil
	}
	d, _ := v.(*graph.Dict)
	return d
}

// job is one call that takes a while.
type job struct {
	s    *Server
	warn func(string) // for messages to the user, in order
	say  func(string) // reports what is being done
}

// do runs the work of a call: when it is its turn, within the time limit, with
// progress notifications if the client asked for them. A panic fails the call,
// not the server.
func (s *Server) do(ctx context.Context, req *mcp.CallToolRequest, work func(context.Context, job) error) (warnings []string, err error) {
	limited, cancel := ctx, func() {}
	if s.cfg.Timeout > 0 {
		limited, cancel = context.WithTimeout(ctx, s.cfg.Timeout)
	}
	defer cancel()
	say, stop := s.progress(limited, req)
	defer stop()

	select {
	case s.running <- struct{}{}:
	default:
		say("Waiting for another diagram")
		select {
		case s.running <- struct{}{}:
		case <-limited.Done():
			return nil, s.ended(ctx, limited.Err())
		}
	}
	defer func() { <-s.running }()

	defer func() {
		if p := recover(); p != nil {
			err = s.crashed(req.Params.Name, p)
		}
	}()
	j := job{s: s, say: say, warn: func(m string) {
		s.cfg.Logger.Warn(m, "tool", req.Params.Name)
		warnings = append(warnings, m)
	}}
	if err := work(limited, j); err != nil {
		return nil, s.ended(ctx, err)
	}
	return warnings, nil
}

// ended explains an error that comes from the time limit.
func (s *Server) ended(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf("stopped after the time limit of %s (GOCASSO_TIMEOUT_MINUTES)", s.cfg.Timeout)
	}
	return err
}

// progress returns a function that tells the client what is being done, and one
// that ends the reports. The last report is repeated, so that a client that
// gives up on silent calls does not.
func (s *Server) progress(ctx context.Context, req *mcp.CallToolRequest) (say func(string), stop func()) {
	token := req.Params.GetProgressToken()
	if token == nil {
		return func(string) {}, func() {}
	}
	var mu sync.Mutex
	started, count, last := time.Now(), 0, "Starting"
	send := func(message string) { // with mu
		count++
		if err := req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
			ProgressToken: token, Progress: float64(count), Message: message,
		}); err != nil {
			s.cfg.Logger.Debug("progress not sent", "err", err)
		}
	}
	quit, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(s.heartbeat)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ctx.Done():
				return
			case <-tick.C:
				mu.Lock()
				send(fmt.Sprintf("%s (%s)", last, time.Since(started).Round(time.Second)))
				mu.Unlock()
			}
		}
	}()
	return func(message string) {
			mu.Lock()
			defer mu.Unlock()
			message = strings.TrimSpace(message)
			last = message
			send(message)
		}, func() {
			close(quit)
			<-finished // none may follow the result
		}
}

// environment returns the value of the first variable that is set.
func (s *Server) environment(names ...string) string {
	for _, name := range names {
		for _, e := range s.cfg.Environ {
			if v, ok := strings.CutPrefix(e, name+"="); ok && v != "" {
				return v
			}
		}
	}
	return ""
}
