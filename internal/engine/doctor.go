package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
)

// Status says how good a [Finding] is.
type Status int

// The states of a finding.
const (
	StatusOK Status = iota
	// StatusNote is something that is missing and only some runs need.
	StatusNote
	// StatusProblem keeps gocasso from working as it was set up.
	StatusProblem
)

// Finding is one line of what [Examine] found.
type Finding struct {
	Section, Name string
	Status        Status
	Text          string
}

// Setting is an environment variable that gocasso reads.
type Setting struct {
	Name string
	// Fallback is TerraVision's name for it, which counts if Name is not set, or "".
	Fallback string
	secret   bool
}

// Settings returns the environment variables that gocasso has of its own.
func Settings() []Setting {
	list := []Setting{
		{Name: "GOCASSO_ENGINE", Fallback: "TERRAVISION_ENGINE"},
		{Name: compatVariable},
		{Name: RedactVariable},
		{Name: correctionsVariable}, // TerraVision has no such thing
	}
	for _, name := range []string{
		"TIMEOUT_MINUTES", "MAX_NODES", "MAX_EDGES", "MAX_DEPTH", "MAX_ADDRESS", "MAX_INPUT_MB", "AGENTCORE",
		"OLLAMA_HOST", "OLLAMA_MODEL", "OLLAMA_NUM_CTX", "RESTAPI_URL", "RESTAPI_KEY", "RESTAPI_MODEL",
		"BEDROCK_REGION", "BEDROCK_MODEL_ID", "AI_TEMPERATURE", "AI_MAX_TOKENS", "AI_TIMEOUT",
	} {
		list = append(list, Setting{Name: "GOCASSO_" + name, Fallback: "TV_" + name, secret: strings.HasPrefix(name, "RESTAPI_") || name == "OLLAMA_HOST"})
	}
	return list
}

// toolTimeout is for asking a program for its version.
const toolTimeout = 20 * time.Second

// Examine looks at what [Compile] and [Render] would find with these options:
// engines, other programs, folders, and what is in the binary. It changes
// nothing and uses no network.
func Examine(ctx context.Context, opt Options) []Finding {
	x := examiner{opt: opt.Ingest}
	x.engines(ctx)
	x.credentials()
	x.tools()
	x.folders()
	x.embedded()
	x.settings()
	return x.found
}

type examiner struct {
	opt   IngestOptions
	found []Finding
}

func (x *examiner) add(section, name string, status Status, format string, args ...any) {
	x.found = append(x.found, Finding{section, name, status, fmt.Sprintf(format, args...)})
}

func (x *examiner) engines(ctx context.Context) {
	const section = "Engine, for Terraform code"
	env := append(append([]string{}, x.opt.Env...), "CHECKPOINT_DISABLE=1") // no question about new versions
	choice, reason := x.opt.Engine, "asked for with --engine"
	for _, name := range []string{"GOCASSO_ENGINE", "TERRAVISION_ENGINE"} {
		if v := tfexec.Getenv(env, name); choice == "" && v != "" {
			choice, reason = v, "set with "+name
		}
	}
	auto := choice == "" || strings.EqualFold(choice, "auto")
	chosen, err := tfexec.Select(x.opt.Engine, env)
	version := func(e tfexec.Engine) (string, error) {
		limited, cancel := context.WithTimeout(ctx, toolTimeout)
		defer cancel()
		v, err := tfexec.CheckVersion(limited, e, env)
		return v.Product + " " + v.Number, err
	}
	switch {
	case errors.Is(err, tfexec.ErrEngineNotFound) && auto:
		x.add(section, "used", StatusNote, "none: neither terraform nor tofu is in the PATH. Graph files, tfdata.json and plan files work without.")
	case err != nil:
		x.add(section, "used", StatusProblem, "%v", err)
	default:
		if auto {
			reason = "the first of terraform and tofu that is in the PATH"
			if tofu := tfexec.Find("tofu", env); chosen.Name == "terraform" && tofu != "" {
				reason += "; for a folder with .tofu files, which Terraform cannot read, tofu is used"
			} else if chosen.Name == "terraform" {
				reason += "; a folder with .tofu files needs tofu, which is not there"
			}
		}
		v, err := version(chosen)
		if err != nil {
			x.add(section, "used", StatusProblem, "%s, %s: %v", chosen.Path, reason, err)
		} else {
			x.add(section, "used", StatusOK, "%s, %s (%s)", v, chosen.Path, reason)
		}
	}
	for _, name := range []string{"terraform", "tofu"} {
		path := tfexec.Find(name, env)
		if path == "" || path == chosen.Path {
			continue
		}
		if v, err := version(tfexec.Engine{Name: name, Path: path}); err != nil {
			x.add(section, "also there", StatusNote, "%s: %v", path, err)
		} else {
			x.add(section, "also there", StatusOK, "%s, %s (--engine %s)", v, path, name)
		}
	}
}

// credentials says for each cloud whether a login seems to be set up, from the
// environment and from the files where the providers look. It shows no values,
// opens no file and asks nobody, so whether a login works is not known.
func (x *examiner) credentials() {
	const section = "Cloud logins, for Terraform code"
	env := func(name string) string { return tfexec.Getenv(x.opt.Env, name) }
	variables := func(names ...string) string {
		for _, n := range names {
			if env(n) == "" {
				return ""
			}
		}
		return strings.Join(names, " and ") + " in the environment"
	}
	file := func(path string) string {
		if info, err := os.Stat(path); path != "" && err == nil && !info.IsDir() {
			return path
		}
		return ""
	}
	inHome := func(parts ...string) string {
		if x.opt.HomeDir == "" {
			return ""
		}
		return filepath.Join(append([]string{x.opt.HomeDir}, parts...)...)
	}
	or := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	for _, cloud := range []struct {
		name  string
		signs []string
		none  string
	}{
		{"AWS", []string{
			variables("AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"), variables("AWS_PROFILE"), variables("AWS_WEB_IDENTITY_TOKEN_FILE"),
			file(or(env("AWS_SHARED_CREDENTIALS_FILE"), inHome(".aws", "credentials"))), file(or(env("AWS_CONFIG_FILE"), inHome(".aws", "config"))),
		}, "none found; placeholders are used then, or with --mockcreds"},
		{"Google Cloud", []string{
			variables("GOOGLE_CREDENTIALS"), variables("GOOGLE_OAUTH_ACCESS_TOKEN"), file(env("GOOGLE_APPLICATION_CREDENTIALS")),
			file(filepath.Join(or(env("CLOUDSDK_CONFIG"), inHome(".config", "gcloud")), "application_default_credentials.json")),
		}, "none found; placeholders are used then, or with --mockcreds"},
		{"Azure", []string{
			variables("ARM_CLIENT_ID", "ARM_TENANT_ID"), variables("ARM_USE_MSI"),
			file(filepath.Join(or(env("AZURE_CONFIG_DIR"), inHome(".azure")), "azureProfile.json")),
		}, "none found; placeholders are used then, or with --mockcreds"},
	} {
		found := slices.DeleteFunc(cloud.signs, func(s string) bool { return s == "" })
		if len(found) > 0 {
			x.add(section, cloud.name, StatusOK, "seems to be set up: %s (not tried)", found[0])
		} else {
			x.add(section, cloud.name, StatusNote, "%s", cloud.none)
		}
	}
	x.add(section, "without one", StatusOK, "AWS, Google Cloud and Azure code can be planned with placeholder credentials; limits: data sources "+
		"that look up existing resources fail, and the providers azuread and azapi need a login")
}

func (x *examiner) tools() {
	const section = "Other programs, all optional"
	for _, tool := range []struct{ name, use string }{
		{"git", "sources and modules in Git repositories"},
		{"terragrunt", "Terragrunt code"},
		{"checkov", "html --security"},
		{"trivy", "html --security"},
		{"dot", "--layout dot"},
	} {
		if path := tfexec.Find(tool.name, x.opt.Env); path != "" {
			x.add(section, tool.name, StatusOK, "%s", path)
		} else {
			x.add(section, tool.name, StatusNote, "not found; only for %s", tool.use)
		}
	}
}

func (x *examiner) folders() {
	const section = "Folders"
	folder := func(name, dir, use string, bad Status, without string) {
		if dir == "" {
			x.add(section, name, bad, "unknown, as the environment names no home folder; %s", without)
			return
		}
		state := ""
		existing := dir
		for {
			if info, err := os.Stat(existing); err == nil {
				if !info.IsDir() {
					x.add(section, name, bad, "%s: %s is not a folder; %s", dir, existing, without)
					return
				}
				break
			}
			state = ", made when needed"
			parent := filepath.Dir(existing)
			if parent == existing {
				break
			}
			existing = parent
		}
		f, err := os.CreateTemp(existing, ".gocasso-doctor-*")
		if err == nil {
			err = errors.Join(f.Close(), os.Remove(f.Name()))
		}
		if err != nil {
			x.add(section, name, bad, "%s: cannot be written: %v; %s", dir, err, without)
			return
		}
		x.add(section, name, StatusOK, "%s (%s%s)", dir, use, state)
	}
	folder("cache", x.opt.CacheDir, "downloaded modules, lock files", StatusNote,
		"without it, only code whose modules are all on disk can be planned, and not --in-place")
	folder("temporary", os.TempDir(), "private copies of the code while an engine runs", StatusProblem,
		"Terraform code cannot be planned")
}

func (x *examiner) embedded() {
	const section = "In this binary"
	n := 0
	if icons.HasEmbedded() {
		// The file system is in memory, so there are no errors.
		_ = fs.WalkDir(icons.NewSet(nil).FS(), ".", func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				n++
			}
			return err
		})
	}
	if n > 0 {
		x.add(section, "icons", StatusOK, "%d images; terms: gocasso icons licenses", n)
	} else {
		x.add(section, "icons", StatusNote, "none (built with -tags noicons): resources are drawn without pictures")
	}
	font := icons.FontRegular()
	x.add(section, "font", StatusOK, "%s %s", font.Family, font.Version)
	x.add(section, "layout", StatusOK, "%s", layoutSummary())
	x.add(section, "formats", StatusOK, "%s", strings.Join(Formats(), ", "))
}

// layoutSummary lists the layout engines of this build.
func layoutSummary() string {
	names := Layouts()
	for i, name := range names {
		switch name {
		case DefaultLayout:
			names[i] += " (default)"
		case "dot":
			names[i] += " (runs Graphviz)"
		}
	}
	return strings.Join(names, ", ")
}

func (x *examiner) settings() {
	const section = "Settings in the environment"
	n := len(x.found)
	for _, s := range Settings() {
		value, name := tfexec.Getenv(x.opt.Env, s.Name), s.Name
		if value == "" && s.Fallback != "" {
			value, name = tfexec.Getenv(x.opt.Env, s.Fallback), s.Fallback
		}
		if value == "" {
			continue
		}
		if _, bare, _ := strings.Cut(name, "_"); slices.Contains(limitNames(), bare) {
			if _, err := limit(strings.TrimSpace(value)); err != nil {
				x.add(section, name, StatusProblem, "%v", err)
				continue
			}
		}
		if s.Name == compatVariable || s.Name == correctionsVariable {
			if _, err := CorrectionsFrom([]string{s.Name + "=" + value}, "", nil); err != nil {
				x.add(section, name, StatusProblem, "%v", err)
				continue
			}
		}
		if s.Name == RedactVariable {
			if _, err := ParseRedact(value); err != nil {
				x.add(section, name, StatusProblem, "%v", err)
				continue
			}
		}
		if s.secret {
			value = "(set)"
		}
		x.add(section, name, StatusOK, "%s", value)
	}
	if len(x.found) == n {
		x.add(section, "none", StatusOK, "all defaults")
	}
}
