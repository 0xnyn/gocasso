package ai

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake is a server that records the requests and answers with answer.
type fake struct {
	*httptest.Server
	mu      sync.Mutex // a request that was given up may still arrive with the next
	paths   []string
	bodies  [][]byte
	headers []http.Header
}

func newFake(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, body map[string]any)) *fake {
	t.Helper()
	f := &fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.paths, f.bodies, f.headers = append(f.paths, r.Method+" "+r.URL.EscapedPath()), append(f.bodies, data), append(f.headers, r.Header)
		f.mu.Unlock()
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		answer(w, r, body)
	}))
	t.Cleanup(f.Close)
	return f
}

// pieces sends text in pieces of n bytes, each on its own.
func pieces(w http.ResponseWriter, text []byte, n int) {
	for len(text) > 0 {
		k := min(n, len(text))
		_, _ = w.Write(text[:k])
		_ = http.NewResponseController(w).Flush()
		text = text[k:]
	}
}

func backendFor(t *testing.T, name string, environ ...string) Backend {
	t.Helper()
	cfg, warnings, err := ConfigFrom(name, environ)
	if err != nil || len(warnings) > 0 {
		t.Fatal(warnings, err)
	}
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func restEnv(url string, more ...string) []string {
	return append([]string{"TV_RESTAPI_URL=" + url + "/v1/chat/completions", "TV_RESTAPI_KEY=sk-test-key", "TV_RESTAPI_MODEL=m"}, more...)
}

// noAWS hides the AWS credentials of this machine and points the SDK at a fake.
func noAWS(t *testing.T, url string) {
	t.Helper()
	for _, name := range []string{
		"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_SESSION_TOKEN", "AWS_BEARER_TOKEN_BEDROCK", "AWS_ROLE_ARN", "AWS_WEB_IDENTITY_TOKEN_FILE",
		"AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_ENDPOINT_URL_STS", "AWS_ENDPOINT_URL_BEDROCK_RUNTIME",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_ACCESS_KEY", "AWS_SECRET_KEY",
	} {
		t.Setenv(name, "")
	}
	none := t.TempDir() + "/none"
	t.Setenv("AWS_CONFIG_FILE", none)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", none)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	t.Setenv("AWS_ENDPOINT_URL", url)
}

func fakeAWS(t *testing.T, url string) {
	t.Helper()
	noAWS(t, url)
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAFAKEFAKEFAKEFAKE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "fake")
}

// frame encodes one message of AWS's event stream, written from its description
// rather than with the SDK, so that the two check each other.
//
//nolint:gosec // the lengths are small, and headers come in pairs
func frame(payload string, headers ...string) []byte {
	var head bytes.Buffer
	for i := 0; i < len(headers); i += 2 {
		head.WriteByte(byte(len(headers[i])))
		head.WriteString(headers[i])
		head.WriteByte(7) // a string
		_ = binary.Write(&head, binary.BigEndian, uint16(len(headers[i+1])))
		head.WriteString(headers[i+1])
	}
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(16+head.Len()+len(payload)))
	_ = binary.Write(&b, binary.BigEndian, uint32(head.Len()))
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(b.Bytes()))
	b.Write(head.Bytes())
	b.WriteString(payload)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(b.Bytes()))
	return b.Bytes()
}

func event(kind, payload string) []byte {
	return frame(payload, ":event-type", kind, ":content-type", "application/json", ":message-type", "event")
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// streams are the recorded shapes of a whole reply, for each backend.
func streams(backend string, parts ...string) []byte {
	var b bytes.Buffer
	switch backend {
	case RESTAPI:
		b.WriteString(": keep-alive\n\nevent: x\ndata: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":null},\"finish_reason\":null}]}\n\n")
		b.WriteString("data: not json\n\ndata: {\"choices\":[]}\r\n\r\n")
		for _, p := range parts {
			fmt.Fprintf(&b, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":null}]}\n\n", quoteJSON(p))
		}
		b.WriteString("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"after the end\"}}]}\n\n")
	case Ollama:
		for _, p := range parts {
			fmt.Fprintf(&b, "{\"model\":\"llama3\",\"created_at\":\"2026-12-23T10:00:00Z\",\"message\":{\"role\":\"assistant\",\"content\":%s},\"done\":false}\n", quoteJSON(p))
		}
		b.WriteString("{\"model\":\"llama3\",\"message\":{\"role\":\"assistant\",\"content\":\"\"},\"done\":true,\"done_reason\":\"stop\",\"eval_count\":9}\n")
	case Bedrock:
		b.Write(event("messageStart", `{"role":"assistant"}`))
		for _, p := range parts {
			b.Write(event("contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":`+quoteJSON(p)+`}}`))
		}
		b.Write(event("contentBlockStop", `{"contentBlockIndex":0}`))
		b.Write(event("messageStop", `{"stopReason":"end_turn"}`))
		b.Write(event("metadata", `{"usage":{"inputTokens":1,"outputTokens":2,"totalTokens":3},"metrics":{"latencyMs":5}}`))
	}
	return b.Bytes()
}

// serve returns a backend whose server is f.
func serve(t *testing.T, name string, f *fake, more ...string) Backend {
	t.Helper()
	switch name {
	case RESTAPI:
		return backendFor(t, name, restEnv(f.URL, more...)...)
	case Ollama:
		return backendFor(t, name, append([]string{"TV_OLLAMA_HOST=" + f.URL}, more...)...)
	}
	fakeAWS(t, f.URL)
	return backendFor(t, name, more...)
}

func start(w http.ResponseWriter, backend string) {
	w.Header().Set("Content-Type", map[string]string{
		RESTAPI: "text/event-stream", Ollama: "application/x-ndjson", Bedrock: "application/vnd.amazon.eventstream",
	}[backend])
	w.WriteHeader(http.StatusOK)
}

// The reply is the same however the network cuts it, also inside a character,
// and the request is exactly the one that Preview shows.
func TestStreaming(t *testing.T) {
	parts := []string{"format: \"0.2\"\n", "title: Caf", "é 👍 <b>&", "\n", ""}
	want := strings.Join(parts, "")
	const prompt = "Say <this> & \"that\"\n– é"
	for _, name := range Backends() {
		for _, size := range []int{1, 7, 1 << 20} {
			t.Run(fmt.Sprintf("%s/%d", name, size), func(t *testing.T) {
				f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
					start(w, name)
					pieces(w, streams(name, parts...), size)
				})
				b := serve(t, name, f)
				var seen strings.Builder
				reply, err := b.Ask(t.Context(), prompt, Output{
					Text: func(s string) { seen.WriteString(s) }, Note: func(s string) { t.Errorf("note: %s", s) },
				})
				if err != nil || reply != want || seen.String() != want {
					t.Errorf("reply %q, streamed %q, error %v", reply, seen.String(), err)
				}
				preview, err := b.Preview(prompt)
				if err != nil {
					t.Fatal(err)
				}
				var shownBody, sent any
				if json.Unmarshal(preview.Body, &shownBody) != nil || json.Unmarshal(f.bodies[0], &sent) != nil || !reflect.DeepEqual(shownBody, sent) {
					t.Errorf("sent\n%s\npreview\n%s", f.bodies[0], preview.Body)
				}
				if preview.Prompt != prompt || preview.Model != b.Model() || preview.Backend != name || len(f.bodies) != 1 {
					t.Errorf("preview %+v, %d requests", preview, len(f.bodies))
				}
				if _, path, _ := strings.Cut(preview.Endpoint[8:], "/"); f.paths[0] != "POST /"+path {
					t.Errorf("request %s, preview %s", f.paths[0], preview.Endpoint)
				}
			})
		}
	}
}

func TestRequests(t *testing.T) {
	bodyOf := func(name string, environ ...string) string {
		p, err := backendFor(t, name, environ...).Preview("P")
		if err != nil {
			t.Fatal(err)
		}
		return p.Endpoint + " " + string(p.Body)
	}
	rest := restEnv("http://user:pw@h")
	rest[0] += "?key=abc"
	for _, c := range []struct{ got, want string }{
		{bodyOf(RESTAPI, rest...), `http://h/v1/chat/completions {"model":"m","messages":[{"role":"user","content":"P"}],"stream":true,"max_tokens":10000,"temperature":0}`},
		{bodyOf(Ollama), `http://localhost:11434/api/chat {"model":"llama3","messages":[{"role":"user","content":"P"}],"stream":true,"keep_alive":-1,"options":{"seed":42,"top_p":1,"top_k":1,"temperature":0,"num_predict":10000}}`},
		{
			bodyOf(Ollama, "TV_OLLAMA_HOST=gpu.lan:8080", "TV_OLLAMA_MODEL=qwen", "TV_AI_MAX_TOKENS=4000", "TV_AI_TEMPERATURE=", "TV_OLLAMA_NUM_CTX=16384"),
			`http://gpu.lan:8080/api/chat {"model":"qwen","messages":[{"role":"user","content":"P"}],"stream":true,"keep_alive":-1,"options":{"seed":42,"top_p":1,"top_k":1,"num_predict":4000,"num_ctx":16384}}`,
		},
		{bodyOf(Bedrock, "TV_AI_TEMPERATURE=none"), `https://bedrock-runtime.us-east-1.amazonaws.com/model/us.anthropic.claude-haiku-4-5-20251001-v1%3A0/converse-stream {"inferenceConfig":{"maxTokens":10000},"messages":[{"content":[{"text":"P"}],"role":"user"}]}`},
	} {
		if c.got != c.want {
			t.Errorf("got\n%s\nwant\n%s", c.got, c.want)
		}
	}
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { start(w, RESTAPI) })
	if _, err := serve(t, RESTAPI, f).Ask(t.Context(), "P", Output{}); err != nil {
		t.Fatal(err)
	}
	if got := f.headers[0].Get("Authorization"); got != "Bearer sk-test-key" {
		t.Errorf("Authorization: %s", got)
	}
}

//nolint:gosec // not a credential
const refusesMaxTokens = `{"error": {"message": "Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead."}}`

// Issues #215 and #289: a model may refuse either setting, or both in turn.
func TestRESTRetries(t *testing.T) {
	for _, c := range []struct {
		name                       string
		temperature, tokens        bool // refused
		environ                    []string
		requests                   int
		hasTemperature, completion bool // of the last request
	}{
		{"none", false, false, nil, 1, true, false},
		{"temperature", true, false, nil, 2, false, false},
		{"max_tokens", false, true, nil, 2, true, true},
		{"both", true, true, nil, 3, false, true},
		{"temperature left out", true, false, []string{"TV_AI_TEMPERATURE="}, 1, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
				if _, ok := body["temperature"]; ok && c.temperature {
					http.Error(w, `{"error": "Unsupported parameter: Temperature"}`, http.StatusBadRequest)
				} else if _, ok := body["max_tokens"]; ok && c.tokens {
					http.Error(w, refusesMaxTokens, http.StatusBadRequest)
				} else {
					_, _ = w.Write(streams(RESTAPI, "ok"))
				}
			})
			notes := 0
			reply, err := serve(t, RESTAPI, f, append(c.environ, "TV_AI_MAX_TOKENS=4000")...).Ask(t.Context(), "P", Output{Note: func(string) { notes++ }})
			if err != nil || reply != "ok" || len(f.bodies) != c.requests || notes != c.requests-1 {
				t.Fatalf("reply %q, error %v, %d requests, %d notes", reply, err, len(f.bodies), notes)
			}
			var last map[string]any
			if err := json.Unmarshal(f.bodies[len(f.bodies)-1], &last); err != nil {
				t.Fatal(err)
			}
			_, hasTemperature := last["temperature"]
			key, other := "max_tokens", "max_completion_tokens"
			if c.completion {
				key, other = other, key
			}
			if _, ok := last[other]; ok || last[key] != 4000.0 || hasTemperature != c.hasTemperature {
				t.Errorf("last request %v", last)
			}
		})
	}
}

// A server that keeps refusing is not asked for ever.
func TestRESTRetriesEnd(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		http.Error(w, "temperature max_completion_tokens", http.StatusBadRequest)
	})
	if _, err := serve(t, RESTAPI, f).Ask(t.Context(), "P", Output{}); err == nil || len(f.bodies) != 3 {
		t.Errorf("error %v after %d requests", err, len(f.bodies))
	}
}

func TestBedrockRetriesWithoutTemperature(t *testing.T) {
	refuse := "This model doesn't support the temperature field. Remove temperature and try again."
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		if _, ok := body["inferenceConfig"].(map[string]any)["temperature"]; ok {
			w.Header().Set("X-Amzn-ErrorType", "ValidationException")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintf(w, `{"message":%s}`, quoteJSON(refuse))
			return
		}
		start(w, Bedrock)
		_, _ = w.Write(streams(Bedrock, "ok"))
	})
	reply, err := serve(t, Bedrock, f, "TV_AI_MAX_TOKENS=4000").Ask(t.Context(), "P", Output{})
	if err != nil || reply != "ok" || len(f.bodies) != 2 {
		t.Fatalf("reply %q, error %v, %d requests", reply, err, len(f.bodies))
	}
	if !strings.Contains(string(f.bodies[1]), `"inferenceConfig":{"maxTokens":4000}`) {
		t.Errorf("second request %s", f.bodies[1])
	}
	if a := f.headers[0].Get("Authorization"); !strings.HasPrefix(a, "AWS4-HMAC-SHA256 Credential=AKIAFAKEFAKEFAKEFAKE/") || !strings.Contains(a, "/us-east-1/bedrock/aws4_request") {
		t.Errorf("signature %s", a)
	}
}

// The user learns what the server said, but not their own key.
func TestErrors(t *testing.T) {
	awsError := func(status int, kind, message string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Amzn-ErrorType", kind)
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"message":%s}`, quoteJSON(message))
		}
	}
	plain := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, body, status) }
	}
	stream := func(backend string, data []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { start(w, backend); _, _ = w.Write(data) }
	}
	for _, c := range []struct {
		name, backend string
		answer        http.HandlerFunc
		want          []string
	}{
		{"key refused", RESTAPI, plain(401, "{\"error\": {\"message\": \"Invalid API key\nsk-test-key\"}}"), []string{"401", "Invalid API key (hidden)"}},
		{"no text", RESTAPI, plain(503, ""), []string{"503 Service Unavailable"}},
		{"redirect", RESTAPI, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://elsewhere.example/x?k=1", http.StatusTemporaryRedirect)
		}, []string{"307", "https://elsewhere.example/x;"}},
		{"error in the stream", RESTAPI, stream(RESTAPI, []byte("data: {\"error\":{\"message\":\"overloaded\"}}\n\n")), []string{"overloaded"}},
		{"no such model", Ollama, plain(404, `{"error":"model 'llama3' not found"}`), []string{"404", "model 'llama3' not found"}},
		{"error in the stream", Ollama, stream(Ollama, []byte("{\"message\":{\"content\":\"a\"}}\n{\"error\":\"out of memory\"}\n")), []string{"out of memory"}},
		{"not JSON", Ollama, stream(Ollama, []byte("<html>\n")), []string{"not in Ollama's format"}},
		{"no access", Bedrock, awsError(403, "AccessDeniedException", "not authorized to perform: bedrock:InvokeModel"), []string{"AccessDeniedException", "not authorized"}},
		{"error in the stream", Bedrock, stream(Bedrock, append(event("messageStart", `{"role":"assistant"}`),
			frame(`{"message":"slow down"}`, ":exception-type", "throttlingException", ":content-type", "application/json", ":message-type", "exception")...)), []string{"slow down"}},
		{"damaged", Bedrock, stream(Bedrock, bytes.Replace(streams(Bedrock, "abc"), []byte("abc"), []byte("abd"), 1)), []string{"read Bedrock's reply"}},
	} {
		t.Run(c.backend+"/"+c.name, func(t *testing.T) {
			f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ map[string]any) { c.answer(w, r) })
			_, err := serve(t, c.backend, f).Ask(t.Context(), "P", Output{})
			if err == nil {
				t.Fatal("no error")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "sk-test-key") {
				t.Errorf("error %q has the key", err)
			}
		})
	}
}

// A reply that is cut off is used, with a note.
func TestIncompleteReply(t *testing.T) {
	for _, c := range []struct {
		name, backend, want string
		data                []byte
	}{
		{"limit", RESTAPI, "cut off at 10000", []byte("data: {\"choices\":[{\"delta\":{\"content\":\"a\"},\"finish_reason\":\"length\"}]}\n\n")},
		{"end", RESTAPI, "without the end", []byte("data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n")},
		{"limit", Ollama, "cut off", []byte(`{"message":{"content":"a"},"done":true,"done_reason":"length"}`)},
		{"end", Ollama, "without the end", []byte(`{"message":{"content":"a"},"done":false}`)},
		{"limit", Bedrock, "cut off", append(event("contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":"a"}}`), event("messageStop", `{"stopReason":"max_tokens"}`)...)},
	} {
		f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			start(w, c.backend)
			_, _ = w.Write(c.data)
		})
		var notes []string
		reply, err := serve(t, c.backend, f).Ask(t.Context(), "P", Output{Note: func(s string) { notes = append(notes, s) }})
		if err != nil || reply != "a" || len(notes) != 1 || !strings.Contains(notes[0], c.want) {
			t.Errorf("%s/%s: reply %q, notes %q, error %v", c.backend, c.name, reply, notes, err)
		}
	}
}

// A backend that hangs, before or in the middle of its reply, ends with the
// caller's context or after the time of silence.
func TestTimeoutsAndCancellation(t *testing.T) {
	for _, name := range Backends() {
		for _, midway := range []bool{false, true} {
			release := make(chan struct{})
			f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				if midway {
					start(w, name)
					whole := streams(name, "a", "b", "c", "d", "e")
					_, _ = w.Write(whole[:len(whole)/2])
					_ = http.NewResponseController(w).Flush()
				}
				<-release
			})
			t.Run(fmt.Sprintf("%s/midway=%v", name, midway), func(t *testing.T) {
				defer close(release)
				began := time.Now()
				if _, err := serve(t, name, f, "TV_AI_TIMEOUT=150ms").Ask(t.Context(), "P", Output{}); !errors.Is(err, ErrSilent) {
					t.Errorf("silence: %v", err)
				}
				b := serve(t, name, f)
				ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
				defer cancel()
				if _, err := b.Ask(ctx, "P", Output{}); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("deadline: %v", err)
				}
				ctx, cancel = context.WithCancel(t.Context())
				time.AfterFunc(150*time.Millisecond, cancel)
				if _, err := b.Ask(ctx, "P", Output{}); !errors.Is(err, context.Canceled) {
					t.Errorf("cancel: %v", err)
				}
				if d := time.Since(began); d > 10*time.Second {
					t.Errorf("took %s", d)
				}
			})
		}
	}
}

// Silence counts from the last piece, not from the start.
func TestSlowReplyIsNotSilence(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		start(w, Ollama)
		for range 8 {
			pieces(w, []byte(`{"message":{"content":"a"}}`+"\n"), 100)
			time.Sleep(100 * time.Millisecond)
		}
		_, _ = w.Write([]byte(`{"done":true}`))
	})
	if reply, err := serve(t, Ollama, f, "TV_AI_TIMEOUT=500ms").Ask(t.Context(), "P", Output{}); err != nil || reply != "aaaaaaaa" {
		t.Error(reply, err)
	}
}

func TestCheck(t *testing.T) {
	const identity = `<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult>` +
		`<Arn>arn:aws:iam::123456789012:user/u</Arn><UserId>U</UserId><Account>123456789012</Account></GetCallerIdentityResult></GetCallerIdentityResponse>`
	status := 0
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		w.WriteHeader(status)
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, identity)
		}
	})
	for _, c := range []struct {
		backend, want, request string
		status                 int
		fails                  bool
	}{
		{Ollama, "Ollama reachable at " + f.URL + " (model llama3)", "GET /api/tags", 200, false},
		{Ollama, "500", "GET /api/tags", 500, true},
		{RESTAPI, "(status 405, model m)", "GET /v1/chat/completions", 405, false}, // any answer will do
		{Bedrock, "account 123456789012, region us-east-1", "POST /", 200, false},
		{Bedrock, "could not verify", "POST /", 403, true},
	} {
		status = c.status
		line, err := serve(t, c.backend, f).Check(t.Context())
		if err != nil {
			line = err.Error()
		}
		if (err != nil) != c.fails || !strings.Contains(line, c.want) || f.paths[len(f.paths)-1] != c.request {
			t.Errorf("%s: %q, %v, request %s", c.backend, line, err, f.paths[len(f.paths)-1])
		}
		for _, body := range f.bodies {
			if strings.Contains(string(body), "aws_") {
				t.Errorf("%s: the check sends %s", c.backend, body)
			}
		}
	}
	for _, h := range f.headers {
		if h.Get("Authorization") == "Bearer sk-test-key" {
			t.Error("the check sends the key")
		}
	}

	noAWS(t, f.URL)
	if _, err := backendFor(t, Bedrock).Check(t.Context()); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("without credentials: %v", err)
	}
	f.Close()
	for _, b := range []Backend{backendFor(t, RESTAPI, restEnv(f.URL)...), backendFor(t, Ollama, "TV_OLLAMA_HOST="+f.URL)} {
		if _, err := b.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "cannot reach "+f.URL) {
			t.Errorf("%s without a server: %v", b.Name(), err)
		}
	}
}

func TestNotConfigured(t *testing.T) {
	b := backendFor(t, RESTAPI, "TV_RESTAPI_MODEL=m")
	_, checked := b.Check(t.Context())
	_, asked := b.Ask(t.Context(), "P", Output{})
	_, shown := b.Preview("P")
	for _, err := range []error{checked, asked, shown} {
		if !errors.Is(err, ErrNotConfigured) || !strings.Contains(err.Error(), "GOCASSO_RESTAPI_URL, GOCASSO_RESTAPI_KEY (") {
			t.Errorf("got %v", err)
		}
	}
	if _, err := backendFor(t, Ollama, "TV_OLLAMA_HOST=ftp://x").Preview("P"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("got %v", err)
	}
}

func TestConfig(t *testing.T) {
	temperature := func(environ ...string) string {
		cfg, warnings, err := ConfigFrom(Ollama, environ)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Temperature == nil {
			return fmt.Sprint("none ", len(warnings))
		}
		return fmt.Sprint(*cfg.Temperature, " ", len(warnings))
	}
	tokens := func(environ ...string) string {
		cfg, warnings, err := ConfigFrom(Ollama, environ)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(cfg.MaxTokens, " ", len(warnings))
	}
	host := func(environ ...string) string {
		cfg, _, err := ConfigFrom("OLLAMA", environ)
		if err != nil {
			t.Fatal(err)
		}
		u, err := ollamaURL(cfg.OllamaHost)
		if err != nil {
			t.Fatal(err)
		}
		return u.String()
	}
	for i, c := range [][2]string{
		{temperature(), "0 0"},
		{temperature("TV_AI_TEMPERATURE="), "none 0"},
		{temperature("TV_AI_TEMPERATURE=none"), "none 0"},
		{temperature("TV_AI_TEMPERATURE=0.3"), "0.3 0"},
		{temperature("TV_AI_TEMPERATURE=hot"), "0 1"},
		{temperature("TV_AI_TEMPERATURE=nan"), "0 1"},
		{temperature("TV_AI_TEMPERATURE=0.3", "GOCASSO_AI_TEMPERATURE="), "none 0"},
		{tokens(), "10000 0"},
		{tokens("TV_AI_MAX_TOKENS=4000"), "4000 0"},
		{tokens("TV_AI_MAX_TOKENS=4000", "GOCASSO_AI_MAX_TOKENS=5000"), "5000 0"},
		{tokens("TV_AI_MAX_TOKENS=0"), "10000 1"},
		{tokens("TV_AI_MAX_TOKENS=lots"), "10000 1"},
		{host(), "http://localhost:11434"},
		{host("OLLAMA_HOST=10.0.0.5"), "http://10.0.0.5:11434"},
		{host("OLLAMA_HOST=[::1]:99"), "http://[::1]:99"},
		{host("OLLAMA_HOST=a", "TV_OLLAMA_HOST=https://b/x/"), "https://b/x"},
	} {
		if c[0] != c[1] {
			t.Errorf("%d: got %s, want %s", i, c[0], c[1])
		}
	}
	if _, _, err := ConfigFrom("gpt5", nil); err == nil || !strings.Contains(err.Error(), "bedrock, ollama, restapi") {
		t.Errorf("got %v", err)
	}
	cfg, _, _ := ConfigFrom(RESTAPI, restEnv("http://x"))
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if strings.Contains(fmt.Sprintf(format, cfg), "sk-test-key") {
			t.Errorf("%s shows the key", format)
		}
	}
}

// answers is a backend without a network.
type answers struct {
	Backend
	reply string
	err   error
	asked []string
}

func (a *answers) Name() string  { return "ollama" }
func (a *answers) Model() string { return "llama3" }
func (a *answers) Ask(_ context.Context, prompt string, _ Output) (string, error) {
	a.asked = append(a.asked, prompt)
	return a.reply, a.err
}

func TestAnnotate(t *testing.T) {
	dir := t.TempDir()
	run := func(b Backend, strict bool) (Report, []string, error) {
		t.Helper()
		st := stateOf(t, orders)
		before := st.Graph.Clone()
		var warnings []string
		report, err := Annotate(t.Context(), st, Options{
			Backend: b, SaveDir: dir, SavedIn: []string{dir}, Strict: strict,
			Warn: func(s string) { warnings = append(warnings, s) },
			Now:  func() time.Time { return time.Date(2026, 12, 23, 11, 0, 0, 0, time.FixedZone("", 3600)) },
		})
		if err := unharmed(before, st.Graph, report.Applied.Actors); err != nil {
			t.Error(err)
		}
		return report, warnings, err
	}

	// Nothing saved yet: a failure is a warning, or an error if asked for.
	down := &answers{err: errors.New("connection refused")}
	report, warnings, err := run(down, false)
	if err != nil || !report.Applied.Empty() || report.Failure == nil || len(warnings) != 1 || !strings.Contains(warnings[0], "AI backend ollama: connection refused") {
		t.Errorf("%+v, %q, %v", report, warnings, err)
	}
	if _, _, err := run(down, true); err == nil {
		t.Error("strict: no error")
	}
	for _, reply := range []string{"", "Sure!", "format: \"0.2\"\n", "connect: {a.b: [c.d: x]}"} {
		report, _, err := run(&answers{reply: reply}, false)
		if err != nil || report.Failure == nil || report.File != "" || report.Reply != reply {
			t.Errorf("%q: %+v, %v", reply, report, err)
		}
	}

	b := &answers{reply: good}
	report, _, err = run(b, true)
	if err != nil || !report.Fresh || report.Applied.Title == "" || report.File == "" || len(b.asked) != 1 {
		t.Fatalf("%+v, %v", report, err)
	}
	if by := *report.Applied.GeneratedBy; by != (GeneratedBy{"ollama", "llama3", "2026-12-23T10:00:00Z"}) {
		t.Errorf("generated by %v", by)
	}

	// Issue #214: what was saved is used without a backend, and if one fails.
	for _, b := range []Backend{nil, down} {
		report, _, err := run(b, false)
		if err != nil || report.Fresh || report.Applied.Title != "Serverless Order Processing" || len(report.Applied.Actors) != 1 {
			t.Errorf("%+v, %v", report, err)
		}
	}

	// A title alone is worth keeping.
	report, warnings, err = run(&answers{reply: "title: Orders\nconnect: {aws_x.fake: [aws_y.fake: x]}"}, true)
	if err != nil || report.Applied.Summary() != "a title" || len(warnings) != 1 {
		t.Errorf("%+v, %q, %v", report, warnings, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Annotate(ctx, stateOf(t, orders), Options{Backend: &answers{err: ctx.Err()}}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// From the state to the diagram's annotations through each real backend.
func TestAnnotateThroughBackends(t *testing.T) {
	for _, name := range Backends() {
		f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			start(w, name)
			pieces(w, streams(name, slices.Collect(slices.Values(strings.SplitAfter(good, " ")))...), 100)
		})
		st := stateOf(t, orders)
		report, err := Annotate(t.Context(), st, Options{Backend: serve(t, name, f), Strict: true})
		if err != nil || report.Applied.Summary() != "a title, 1 arrow label, 1 actor, 1 flow" || !st.Graph.Has("tv_aws_users.users") {
			t.Errorf("%s: %+v, %v", name, report, err)
		}
	}
}
