package ai

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The backends, by the names that --ai-annotate takes.
const (
	Bedrock = "bedrock"
	Ollama  = "ollama"
	RESTAPI = "restapi"
)

// Backends returns the names of the backends.
func Backends() []string { return []string{Bedrock, Ollama, RESTAPI} }

// The reference's defaults, and a limit of our own on silence.
const (
	defaultMaxTokens     = 10000
	defaultBedrockRegion = "us-east-1"
	defaultBedrockModel  = "us.anthropic.claude-haiku-4-5-20251001-v1:0"
	defaultOllamaHost    = "http://localhost:11434"
	defaultOllamaModel   = "llama3"
	ollamaPort           = "11434"

	defaultSilence = 5 * time.Minute
	// Ollama loads the model and reads the whole prompt before its first word.
	defaultOllamaSilence = 15 * time.Minute
)

// Secret is a text that does not show when it is printed.
type Secret string

func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "(hidden)"
}

// GoString hides the text from %#v too.
func (s Secret) GoString() string { return strconv.Quote(s.String()) }

// Config chooses a backend and its settings. Start from [ConfigFrom].
type Config struct {
	// Backend is one of [Backends].
	Backend string
	// Temperature is nil to leave it out of the request.
	Temperature *float64
	// MaxTokens limits the reply.
	MaxTokens int
	// Silence is how long a backend may send nothing before we give up; 0
	// means no limit. The caller's context limits the time as a whole.
	Silence time.Duration

	// RESTURL is the full address of the chat completions endpoint.
	RESTURL   string
	RESTKey   Secret
	RESTModel string

	OllamaHost  string
	OllamaModel string
	// OllamaContext is the size of the context window to ask for (num_ctx), or
	// 0 for the server's default.
	OllamaContext int

	BedrockRegion string
	BedrockModel  string
	// BedrockToken says that the environment has a Bedrock API key, which the
	// AWS SDK uses instead of credentials.
	BedrockToken bool
}

// environment looks settings up by their name without prefix.
type environment map[string]string

func environmentOf(environ []string) environment {
	env := environment{}
	for _, entry := range environ {
		if name, value, ok := strings.Cut(entry, "="); ok {
			env[name] = value
		}
	}
	return env
}

// lookup returns GOCASSO_name if it is set, also to nothing, or else TV_name.
func (e environment) lookup(name string) (value, variable string, ok bool) {
	for _, prefix := range []string{"GOCASSO_", "TV_"} {
		if value, ok := e[prefix+name]; ok {
			return strings.TrimSpace(value), prefix + name, true
		}
	}
	return "", "", false
}

// text returns the first of the two that is not empty, or the fallback.
func (e environment) text(name, fallback string) string {
	for _, prefix := range []string{"GOCASSO_", "TV_"} {
		if v := strings.TrimSpace(e[prefix+name]); v != "" {
			return v
		}
	}
	return fallback
}

// ConfigFrom reads the settings of a backend from an environment in the form of
// os.Environ. Each variable is TV_x, as in TerraVision, or GOCASSO_x, which
// wins. The warnings are about values that cannot be used and were replaced by
// the default. Only an unknown backend is an error; what else is missing,
// [Backend] reports when it is used.
func ConfigFrom(backend string, environ []string) (cfg Config, warnings []string, err error) {
	name := strings.ToLower(strings.TrimSpace(backend))
	switch name {
	case Bedrock, Ollama, RESTAPI:
	default:
		return Config{}, nil, fmt.Errorf("unknown AI backend %q; must be one of %s", backend, strings.Join(Backends(), ", "))
	}
	env := environmentOf(environ)
	warn := func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }
	positive := func(name string, fallback int, otherwise string) int {
		raw := env.text(name, "")
		if raw == "" {
			return fallback
		}
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return n
		}
		_, variable, _ := env.lookup(name)
		warn("%s=%q is not a positive whole number; using %s", variable, raw, otherwise)
		return fallback
	}

	zero := 0.0
	cfg = Config{
		Backend:       name,
		Temperature:   &zero,
		MaxTokens:     positive("AI_MAX_TOKENS", defaultMaxTokens, strconv.Itoa(defaultMaxTokens)),
		Silence:       defaultSilence,
		RESTURL:       env.text("RESTAPI_URL", ""),
		RESTKey:       Secret(env.text("RESTAPI_KEY", "")),
		RESTModel:     env.text("RESTAPI_MODEL", ""),
		OllamaHost:    env.text("OLLAMA_HOST", ""),
		OllamaModel:   env.text("OLLAMA_MODEL", defaultOllamaModel),
		OllamaContext: positive("OLLAMA_NUM_CTX", 0, "the server's default"),
		BedrockRegion: env.text("BEDROCK_REGION", defaultBedrockRegion),
		BedrockModel:  env.text("BEDROCK_MODEL_ID", defaultBedrockModel),
		BedrockToken:  env["AWS_BEARER_TOKEN_BEDROCK"] != "",
	}
	if cfg.OllamaHost == "" {
		// Ollama's own variable.
		cfg.OllamaHost = strings.TrimSpace(env["OLLAMA_HOST"])
	}
	if cfg.OllamaHost == "" {
		cfg.OllamaHost = defaultOllamaHost
	}
	if name == Ollama {
		cfg.Silence = defaultOllamaSilence
	}
	if raw, variable, ok := env.lookup("AI_TEMPERATURE"); ok {
		if raw == "" || strings.EqualFold(raw, "none") {
			cfg.Temperature = nil
		} else if t, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(t) && !math.IsInf(t, 0) {
			cfg.Temperature = &t
		} else {
			warn("%s=%q is not a number; using 0. Set it empty to leave it out", variable, raw)
		}
	}
	if raw := env.text("AI_TIMEOUT", ""); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			cfg.Silence = d
		} else {
			_, variable, _ := env.lookup("AI_TIMEOUT")
			warn("%s=%q is not a time such as 90s or 10m; using %s", variable, raw, cfg.Silence)
		}
	}
	return cfg, warnings, nil
}

// ollamaURL completes a host the way Ollama itself does: localhost, or
// 10.0.0.5:8080, means http and port 11434 unless they say otherwise.
func ollamaURL(host string) (*url.URL, error) {
	text := strings.TrimSpace(host)
	bare := !strings.Contains(text, "://")
	if bare {
		text = "http://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: the Ollama host must be an address such as %s", ErrNotConfigured, defaultOllamaHost)
	}
	if bare && u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), ollamaPort)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery, u.Fragment = "", ""
	return u, nil
}
