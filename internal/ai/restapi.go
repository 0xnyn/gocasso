package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// restAPI is any server with OpenAI's /v1/chat/completions.
type restAPI struct {
	cfg    Config
	client *http.Client
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type restRequest struct {
	Model               string    `json:"model"`
	Messages            []message `json:"messages"`
	Stream              bool      `json:"stream"`
	MaxTokens           int       `json:"max_tokens,omitempty"`
	MaxCompletionTokens int       `json:"max_completion_tokens,omitempty"`
	Temperature         *float64  `json:"temperature,omitempty"`
}

func (b *restAPI) Name() string  { return RESTAPI }
func (b *restAPI) Model() string { return b.cfg.RESTModel }

func (b *restAPI) configured() error {
	var missing []string
	for _, s := range [][2]string{
		{"RESTAPI_URL", b.cfg.RESTURL}, {"RESTAPI_KEY", string(b.cfg.RESTKey)}, {"RESTAPI_MODEL", b.cfg.RESTModel},
	} {
		if s[1] == "" {
			missing = append(missing, "GOCASSO_"+s[0])
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: set %s (or the same with TV_)", ErrNotConfigured, strings.Join(missing, ", "))
	}
	return nil
}

func (b *restAPI) request(prompt string) restRequest {
	return restRequest{
		Model: b.cfg.RESTModel, Messages: []message{{"user", prompt}}, Stream: true,
		MaxTokens: b.cfg.MaxTokens, Temperature: b.cfg.Temperature,
	}
}

func (b *restAPI) Preview(prompt string) (Preview, error) {
	if err := b.configured(); err != nil {
		return Preview{}, err
	}
	body, err := encode(b.request(prompt))
	return Preview{RESTAPI, b.cfg.RESTModel, shown(b.cfg.RESTURL), prompt, body}, err
}

// Check is check_restapi_endpoint: any answer will do, as a GET without a key
// is an error for most servers.
func (b *restAPI) Check(ctx context.Context) (string, error) {
	if err := b.configured(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	resp, err := call(ctx, b.client, http.MethodGet, b.cfg.RESTURL, nil, nil)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	return fmt.Sprintf("REST API reachable at %s (status %d, model %s)", shown(b.cfg.RESTURL), resp.StatusCode, b.cfg.RESTModel), nil
}

// Ask is _stream_restapi_text.
func (b *restAPI) Ask(ctx context.Context, prompt string, out Output) (reply string, err error) {
	if err := b.configured(); err != nil {
		return "", err
	}
	ctx, alive, stop := watch(ctx, b.cfg.Silence)
	defer stop()
	defer func() { err = because(ctx, err) }()

	resp, err := b.post(ctx, b.request(prompt), out)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	alive()

	c := collector{out: out}
	ended, cut := false, false
	err = eachLine(resp.Body, alive, func(line []byte) (bool, error) {
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			return false, nil // empty, a comment, or a field without text
		}
		data = bytes.TrimSpace(data)
		if string(data) == "[DONE]" {
			ended = true
			return true, nil
		}
		var chunk struct {
			Error   problem `json:"error"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
		}
		if json.Unmarshal(data, &chunk) != nil {
			return false, nil //nolint:nilerr // as the reference: skip it rather than lose the rest
		}
		if chunk.Error != "" {
			return true, errors.New("the server reports an error: " + b.hide(string(chunk.Error)))
		}
		if len(chunk.Choices) == 0 {
			return false, nil
		}
		if reason := chunk.Choices[0].FinishReason; reason != "" {
			ended, cut = true, reason == "length"
		}
		return false, c.add(chunk.Choices[0].Delta.Content)
	})
	if err != nil {
		return "", err
	}
	return c.finish(ended, cut, b.cfg.MaxTokens), nil
}

func (b *restAPI) hide(s string) string {
	return strings.ReplaceAll(s, string(b.cfg.RESTKey), b.cfg.RESTKey.String())
}

// post sends the request, again without the temperature if the model refuses
// it (#215), and with max_completion_tokens if it refuses max_tokens (#289): one
// attempt more for each.
func (b *restAPI) post(ctx context.Context, r restRequest, out Output) (*http.Response, error) {
	header := http.Header{
		"Content-Type":  {"application/json"},
		"Accept":        {"text/event-stream"},
		"Authorization": {"Bearer " + string(b.cfg.RESTKey)},
	}
	for {
		body, err := encode(r)
		if err != nil {
			return nil, err
		}
		resp, err := call(ctx, b.client, http.MethodPost, b.cfg.RESTURL, body, header)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode < 300 {
			return resp, nil
		}
		said := errorBody(resp)
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusBadRequest && r.Temperature != nil && rejectsTemperature(said):
			out.note(temperatureDropped)
			r.Temperature = nil
		case resp.StatusCode == http.StatusBadRequest && r.MaxTokens != 0 && strings.Contains(said, "max_completion_tokens"):
			out.note("the model takes max_completion_tokens instead of max_tokens; asking again with it")
			r.MaxTokens, r.MaxCompletionTokens = 0, r.MaxTokens
		default:
			return nil, statusError(resp, said, b.cfg.RESTKey)
		}
	}
}
