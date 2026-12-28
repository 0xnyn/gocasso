package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrEmptyGraph means that there is nothing to make suggestions for.
	ErrEmptyGraph = errors.New("AI suggestions: the diagram is empty")
	// ErrNotConfigured means that a setting is missing or cannot be used.
	ErrNotConfigured = errors.New("not configured")
	// ErrSilent means that a backend sent nothing for too long.
	ErrSilent = errors.New("the AI backend stopped answering")
)

// Backend is a service that runs a language model.
type Backend interface {
	// Name is one of [Backends].
	Name() string
	// Model names the model.
	Model() string
	// Check finds out whether the backend can be reached with the settings
	// there are, without sending anything about the diagram. It returns a line
	// for the user.
	Check(ctx context.Context) (string, error)
	// Preview returns the request that Ask would send first. It does not use
	// the network.
	Preview(prompt string) (Preview, error)
	// Ask sends the prompt and returns the whole reply. Until then, out gets
	// the pieces as they arrive.
	Ask(ctx context.Context, prompt string, out Output) (string, error)
}

// Output is where a backend reports while it works. Both may be nil.
type Output struct {
	// Text gets the reply, piece by piece.
	Text func(string)
	// Note gets messages for the user, such as that a request is repeated.
	Note func(string)
}

func (o Output) text(s string) {
	if o.Text != nil {
		o.Text(s)
	}
}

func (o Output) note(format string, args ...any) {
	if o.Note != nil {
		o.Note(fmt.Sprintf(format, args...))
	}
}

// Preview is a request that has not been sent.
type Preview struct {
	Backend, Model string
	// Endpoint is the address, without what may be secret in it.
	Endpoint string
	// Prompt is the text for the model, and Body the request with it. Nothing
	// else about the project leaves the machine.
	Prompt string
	Body   []byte
}

func (p Preview) String() string {
	return fmt.Sprintf("Backend:  %s\nModel:    %s\nEndpoint: %s\nSize:     %d bytes\n\n%s",
		p.Backend, p.Model, p.Endpoint, len(p.Body), p.Prompt)
}

// New returns the backend that cfg chooses. It does not use the network, and
// leaves missing settings to the methods of the backend.
func New(cfg Config) (Backend, error) {
	client := &http.Client{
		// The prompt goes where the user said and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	switch cfg.Backend {
	case Bedrock:
		return &bedrock{cfg}, nil
	case Ollama:
		return &ollama{cfg, client}, nil
	case RESTAPI:
		return &restAPI{cfg, client}, nil
	}
	return nil, fmt.Errorf("unknown AI backend %q; must be one of %s", cfg.Backend, strings.Join(Backends(), ", "))
}

const (
	checkTimeout = 5 * time.Second // the reference's
	// maxReply and maxLine protect against a server that never stops.
	maxReply = 4 << 20
	maxLine  = 1 << 20
	// maxErrorBody is how much of an error is read, and maxErrorText how much
	// of that is shown.
	maxErrorBody = 64 << 10
	maxErrorText = 500
)

// watch ends a context with ErrSilent if alive is not called for a while.
func watch(ctx context.Context, silence time.Duration) (watched context.Context, alive func(), stop func()) {
	watched, cancel := context.WithCancelCause(ctx)
	if silence <= 0 {
		return watched, func() {}, func() { cancel(nil) }
	}
	timer := time.AfterFunc(silence, func() { cancel(fmt.Errorf("%w: nothing came for %s", ErrSilent, silence)) })
	return watched, func() { timer.Reset(silence) }, func() {
		timer.Stop()
		cancel(nil)
	}
}

// because returns the reason why ctx ended, if it did, rather than what failed
// as a consequence.
func because(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// encode writes a request body.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, fmt.Errorf("write the request: %w", err)
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

// call sends one HTTP request. An error does not repeat the address, which may
// have a key in it.
func call(ctx context.Context, client *http.Client, method, address string, body []byte, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: the address %s cannot be used", ErrNotConfigured, shown(address))
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := client.Do(req)
	if err != nil {
		var inner *url.Error
		if errors.As(err, &inner) {
			err = inner.Err
		}
		return nil, fmt.Errorf("cannot reach %s: %w", shown(address), err)
	}
	return resp, nil
}

// shown is an address without user, password and parameters.
func shown(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return "(not an address)"
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

// errorBody reads what the server says about an error, on one line.
func errorBody(resp *http.Response) string {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody)) // what there is of it
	return tidy(string(data))
}

// statusError is _raise_with_body: the status with what the server said.
func statusError(resp *http.Response, said string, secret Secret) error {
	text := "the server answered " + resp.Status
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("%s: it redirects to %s; set that address if you trust it", text, shown(resp.Header.Get("Location")))
	}
	if secret != "" {
		said = strings.ReplaceAll(said, string(secret), secret.String())
	}
	if said != "" {
		text += ". It said: " + shorten(said, maxErrorText)
	}
	return errors.New(text)
}

// collector gathers a reply.
type collector struct {
	out  Output
	text strings.Builder
}

func (c *collector) add(s string) error {
	if s == "" {
		return nil
	}
	if c.text.Len()+len(s) > maxReply {
		return fmt.Errorf("the reply is longer than %d bytes", maxReply)
	}
	c.text.WriteString(s)
	c.out.text(s)
	return nil
}

// finish notes when the reply is not complete.
func (c *collector) finish(ended, cut bool, maxTokens int) string {
	switch {
	case cut:
		c.out.note("the reply was cut off at %d tokens; raise GOCASSO_AI_MAX_TOKENS for all of it", maxTokens)
	case !ended:
		c.out.note("the connection ended without the end of the reply; some of it may be missing")
	}
	return c.text.String()
}

// eachLine calls f for each line of a stream until it says stop.
func eachLine(r io.Reader, alive func(), f func(line []byte) (stop bool, err error)) error {
	lines := bufio.NewScanner(readerFunc(func(p []byte) (int, error) {
		n, err := r.Read(p)
		if n > 0 {
			alive()
		}
		return n, err
	}))
	lines.Buffer(nil, maxLine)
	for lines.Scan() {
		if stop, err := f(lines.Bytes()); stop || err != nil {
			return err
		}
	}
	if err := lines.Err(); err != nil {
		return fmt.Errorf("read the reply: %w", err)
	}
	return nil
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// problem is the error of a reply in JSON: a text, or an object with a message.
type problem string

func (p *problem) UnmarshalJSON(data []byte) error {
	var s string
	var o struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &s) != nil {
		if json.Unmarshal(data, &o) == nil && o.Message != "" {
			s = o.Message
		} else if string(data) != "null" {
			s = string(data)
		}
	}
	*p = problem(shorten(tidy(s), maxErrorText))
	return nil
}

const temperatureDropped = "the model does not accept a temperature; asking again without it. " +
	"Set GOCASSO_AI_TEMPERATURE= (empty) to save the first attempt"

// rejectsTemperature is _rejects_temperature.
func rejectsTemperature(message string) bool {
	return strings.Contains(strings.ToLower(message), "temperature")
}
