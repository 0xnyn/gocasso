package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// ollama is a server with Ollama's own protocol.
type ollama struct {
	cfg    Config
	client *http.Client
}

type ollamaRequest struct {
	Model     string        `json:"model"`
	Messages  []message     `json:"messages"`
	Stream    bool          `json:"stream"`
	KeepAlive int           `json:"keep_alive"`
	Options   ollamaOptions `json:"options"`
}

type ollamaOptions struct {
	Seed        int      `json:"seed"`
	TopP        float64  `json:"top_p"`
	TopK        int      `json:"top_k"`
	Temperature *float64 `json:"temperature,omitempty"`
	NumPredict  int      `json:"num_predict"`
	NumCtx      int      `json:"num_ctx,omitempty"`
}

func (b *ollama) Name() string  { return Ollama }
func (b *ollama) Model() string { return b.cfg.OllamaModel }

// request is that of _stream_ollama_text, with the limit on the reply, which
// the reference applies to the other backends only.
func (b *ollama) request(prompt string) ollamaRequest {
	return ollamaRequest{
		Model: b.cfg.OllamaModel, Messages: []message{{"user", prompt}}, Stream: true, KeepAlive: -1,
		Options: ollamaOptions{
			Seed: 42, TopP: 1, TopK: 1, Temperature: b.cfg.Temperature,
			NumPredict: b.cfg.MaxTokens, NumCtx: b.cfg.OllamaContext,
		},
	}
}

func (b *ollama) address(path string) (string, error) {
	u, err := ollamaURL(b.cfg.OllamaHost)
	if err != nil {
		return "", err
	}
	return u.String() + path, nil
}

func (b *ollama) Preview(prompt string) (Preview, error) {
	address, err := b.address("/api/chat")
	if err != nil {
		return Preview{}, err
	}
	body, err := encode(b.request(prompt))
	return Preview{Ollama, b.cfg.OllamaModel, shown(address), prompt, body}, err
}

// Check is check_ollama_server.
func (b *ollama) Check(ctx context.Context) (string, error) {
	address, err := b.address("/api/tags")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	resp, err := call(ctx, b.client, http.MethodGet, address, nil, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", statusError(resp, errorBody(resp), "")
	}
	host, err := b.address("")
	return fmt.Sprintf("Ollama reachable at %s (model %s)", shown(host), b.cfg.OllamaModel), err
}

// Ask is _stream_ollama_text. The reply is one JSON object per line.
func (b *ollama) Ask(ctx context.Context, prompt string, out Output) (reply string, err error) {
	address, err := b.address("/api/chat")
	if err != nil {
		return "", err
	}
	body, err := encode(b.request(prompt))
	if err != nil {
		return "", err
	}
	ctx, alive, stop := watch(ctx, b.cfg.Silence)
	defer stop()
	defer func() { err = because(ctx, err) }()
	resp, err := call(ctx, b.client, http.MethodPost, address, body, http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", statusError(resp, errorBody(resp), "")
	}
	alive()

	c := collector{out: out}
	ended, cut := false, false
	err = eachLine(resp.Body, alive, func(line []byte) (bool, error) {
		if len(bytes.TrimSpace(line)) == 0 {
			return false, nil
		}
		var chunk struct {
			Error      problem `json:"error"`
			Message    message `json:"message"`
			Done       bool    `json:"done"`
			DoneReason string  `json:"done_reason"`
		}
		if err := json.Unmarshal(line, &chunk); err != nil {
			return true, fmt.Errorf("the reply is not in Ollama's format: %w", err)
		}
		if chunk.Error != "" {
			return true, errors.New("Ollama reports an error: " + string(chunk.Error))
		}
		ended, cut = chunk.Done, chunk.DoneReason == "length"
		return chunk.Done, c.add(chunk.Message.Content)
	})
	if err != nil {
		return "", err
	}
	return c.finish(ended, cut, b.cfg.MaxTokens), nil
}
