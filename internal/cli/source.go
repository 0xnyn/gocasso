package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
)

// sourceHelp is the part of the help that draw, html and graph share.
const sourceHelp = `The source is a folder with Terraform or Terragrunt code, the URL of a Git
repository (https://github.com/org/repo//folder?ref=tag), a graph file
(.tvg.json), or a tfdata.json that --debug wrote. An existing plan can be used
with --planfile and --graphfile.

For code, gocasso runs terraform or tofu, init and plan, in a private copy of the
folder. It never applies anything, and does not read or change your state. Plans
run the providers, so use plan files for code that you do not trust. All other
sources need no other program and no network, unless the code calls modules that
are not on disk.

A folder with several Terragrunt units is drawn as one diagram, linked by what
goes from the outputs of one unit into the inputs of another. --stack does the
same for root modules that a manifest lists, and --stack-plans for plans that you
have made of each unit; then no other program runs.`

// sourceFlags are the flags that draw, html and graph share: what to read, and
// how.
type sourceFlags struct {
	source, planFile, graphFile string
	stack, stackPlans, stackMap string
	groupBy                     string
	parallel                    int
	varFiles                    []string
	workspace, engine           string
	upgrade, mockCreds, inPlace bool
	annotate                    string
	simplified                  bool
	debug, debugUnredacted      bool
	redact                      string
	timeout                     time.Duration
	aiBackend                   string
	aiPreview, aiStrict         bool
	ollamaHost, ollamaModel     string
	compat                      string
	corrections                 []string

	corrected engine.Corrections // set by check
	reference bool               // set by check: draw as TerraVision does

	explain bool // set by the explain command
}

func (s *sourceFlags) add(cmd *cobra.Command) {
	f := cmd.Flags()
	f.SortFlags = false // related flags stay together
	f.StringVar(&s.source, "source", ".", "`folder` with Terraform code, Git URL, or JSON file (.tvg.json, tfdata.json)")
	f.StringVar(&s.planFile, "planfile", "", "`file` with a plan as JSON (terraform show -json); needs --graphfile and --source")
	f.StringVar(&s.graphFile, "graphfile", "", "`file` with the graph of that plan (terraform graph)")
	f.StringVar(&s.stack, "stack", "", "draw several root modules as one: a `path` of a folder with Terragrunt units, or of a manifest (YAML); instead of --source")
	f.StringVar(&s.stackPlans, "stack-plans", "", "`folder` with a plan as JSON for each Terragrunt unit, as terragrunt run --all --json-out-dir writes it; nothing is planned then")
	f.StringVar(&s.stackMap, "stack-map", "", "`file` that says which outputs feed which units, for what the code does not say (YAML)")
	f.IntVar(&s.parallel, "parallel", 1, "plan up to this `number` of Terragrunt units at once; each takes memory for its providers")
	f.StringVar(&s.groupBy, "group-by", "", "draw a box for each `unit` of a stack, instead of putting resources into the networks of other units")
	f.StringArrayVar(&s.varFiles, "varfile", nil, "`file` with values for variables (.tfvars); can be repeated")
	f.StringVar(&s.workspace, "workspace", "default", "Terraform `workspace` to plan in")
	f.StringVar(&s.engine, "engine", "", "`program` to plan with: auto, terraform, tofu (default auto: tofu for a folder with .tofu files, else terraform if installed, else tofu)")
	f.BoolVar(&s.upgrade, "upgrade", false, "let init look for newer modules and providers (init -upgrade)")
	f.BoolVar(&s.mockCreds, "mockcreds", false, "plan AWS, Google Cloud or Azure code with placeholder credentials; also tried when there are none")
	f.BoolVar(&s.inPlace, "in-place", false, "plan in the folder itself instead of a copy, for code that is too large to copy")
	f.Var((*timeLimit)(&s.timeout), "timeout", "longest `time` for planning, again for building the graph, and again for drawing, such as 45m, 90s or 1h30m; a number alone is minutes, and 0 no limit (default 20m)")
	f.StringVar(&s.annotate, "annotate", "", "annotation `file` (YAML)")
	f.BoolVar(&s.simplified, "simplified", false, "leave out networks, IAM detail and copies")
	f.StringVar(&s.redact, "redact", "", "`mode` of hiding, in all output: standard hides what is marked or looks like a secret; strict hides all values but sizes, places, address ranges, ports and versions, and the keys of instances (default standard, or what gocasso.yml says)")
	f.StringVar(&s.compat, "compat", "", "`profile` to follow: terravision makes exactly TerraVision's graph and follows its drawing rules, mistakes included; default corrects them")
	f.StringArrayVar(&s.corrections, "correction", nil, "switch a correction on or off, such as `KW-03=on`; can be repeated; gocasso corrections lists them")
}

func (s *sourceFlags) addAI(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&s.aiBackend, "ai-annotate", "", "ask a language model for labels and flows, through this `service`: "+strings.Join(engine.AIBackends(), ", "))
	f.BoolVar(&s.aiPreview, "ai-preview", false, "print what --ai-annotate would send, send nothing and draw nothing")
	f.BoolVar(&s.aiStrict, "ai-strict", false, "fail if the language model gives no suggestions")
	f.StringVar(&s.ollamaHost, "ollama-host", "", "`address` of the Ollama server (default http://localhost:11434)")
	f.StringVar(&s.ollamaModel, "ollama-model", "", "`model` to use with Ollama (default llama3)")
}

func (s *sourceFlags) addDebug(cmd *cobra.Command) {
	f := cmd.Flags()
	f.BoolVar(&s.debug, "debug", false, "show details; for Terraform code and plan files also write tfdata.json, which can be drawn again and has secrets hidden")
	f.BoolVar(&s.debugUnredacted, "debug-unredacted", false, "with --debug, leave the plan's secrets in tfdata.json in clear, passwords included")
}

// check finds mistakes in the command line, before any work is done.
func (s *sourceFlags) check(cmd *cobra.Command) error {
	set := cmd.Flags().Changed
	mistake := func(format string, args ...any) error { return &usageError{fmt.Errorf(format, args...)} }
	switch s.engine = strings.ToLower(s.engine); {
	case s.source == "":
		return mistake("--source is empty")
	case set("engine") && !slices.Contains([]string{"auto", "terraform", "tofu"}, s.engine):
		return mistake("unknown engine %q; there are auto, terraform, tofu", s.engine)
	case s.timeout < 0:
		return mistake("--timeout must not be negative")
	case s.graphFile != "" && s.planFile == "":
		return mistake("--graphfile requires --planfile")
	case s.planFile != "" && (s.graphFile == "" || !set("source")):
		return mistake("--planfile requires --graphfile and --source")
	case s.stack != "" && set("source"):
		return mistake("--stack and --source both name what to draw; use one")
	case s.planFile != "" && (s.stack != "" || s.stackPlans != "" || s.stackMap != "" || s.groupBy != ""):
		return mistake("--planfile is the plan of one root module; for several use --stack-plans, or a manifest with --stack")
	case set("stack") && s.stack == "", set("stack-plans") && s.stackPlans == "", set("stack-map") && s.stackMap == "":
		return mistake("--stack, --stack-plans and --stack-map must name a file or folder")
	case s.parallel < 1:
		return mistake("--parallel must be at least 1")
	case s.debugUnredacted && !s.debug:
		return mistake("--debug-unredacted requires --debug")
	case s.aiBackend == "" && (s.aiPreview || s.aiStrict):
		return mistake("--ai-preview and --ai-strict require --ai-annotate")
	case !strings.EqualFold(s.aiBackend, "ollama") && (set("ollama-host") || set("ollama-model")):
		return mistake("--ollama-host and --ollama-model require --ai-annotate ollama")
	}
	if s.aiBackend != "" {
		if err := engine.CheckAI(s.aiBackend); err != nil {
			return &usageError{err}
		}
	}
	if err := engine.CheckGroupBy(s.groupBy); err != nil {
		return &usageError{err}
	}
	if err := s.checkEngineFlags(set); err != nil {
		return err
	}
	if _, _, err := engine.ReadLimits(os.Environ()); err != nil {
		return &usageError{err}
	}
	if set("compat") && s.compat == "" {
		return mistake("--compat is empty; there are terravision, default")
	}
	var err error
	if s.redact, err = s.chosenRedact(set("redact")); err != nil {
		return &usageError{err}
	}
	if s.redact == engine.RedactStrict && s.debugUnredacted {
		return mistake("--debug-unredacted shows secrets, and --redact strict or %s hides all values; use one of the two", engine.RedactVariable)
	}
	if s.corrected, err = engine.CorrectionsFrom(os.Environ(), s.compat, s.corrections); err != nil {
		return &usageError{err}
	}
	s.reference = engine.ReferenceDrawing(os.Environ(), s.compat)
	return nil
}

// chosenRedact is the mode of hiding that the user chose, or "" for none: then a
// gocasso.yml decides. The flag wins over the environment.
func (s *sourceFlags) chosenRedact(given bool) (string, error) {
	if !given {
		return engine.RedactFrom(os.Environ())
	}
	mode, err := engine.ParseRedact(s.redact)
	if err == nil && mode == "" {
		err = fmt.Errorf("--redact is empty; there are %s", strings.Join(engine.RedactModes(), ", "))
	}
	return mode, err
}

// checkEngineFlags finds options for planning where nothing is planned, and
// variable files that do not exist. TerraVision takes both without a word.
func (s *sourceFlags) checkEngineFlags(set func(string) bool) error {
	for _, file := range s.varFiles {
		if _, err := os.Stat(file); err != nil {
			return &usageError{fmt.Errorf("--varfile %s: no such file", file)}
		}
	}
	if s.stack == "" && s.planFile == "" && strings.HasSuffix(strings.ToLower(s.source), ".json") {
		var several []string
		for _, name := range []string{"stack-plans", "stack-map", "group-by"} {
			if set(name) {
				several = append(several, "--"+name)
			}
		}
		if len(several) > 0 {
			return &usageError{fmt.Errorf("%s: only for several root modules; %s is a finished graph or a recorded run", strings.Join(several, ", "), s.source)}
		}
	}
	engineFlags := []string{"varfile", "workspace", "engine", "upgrade", "mockcreds", "in-place", "parallel"}
	why := ""
	switch info, err := os.Stat(s.stack); {
	case s.stackPlans != "":
		why = "the plans in " + s.stackPlans + " are made already"
	case s.stack != "" && err == nil && !info.IsDir():
		why = s.stack + " lists plans that are made already"
	case s.stack == "" && s.planFile == "" && strings.HasSuffix(strings.ToLower(s.source), ".json"):
		why = s.source + " is a finished graph or a recorded run, and nothing is planned"
	default:
		return nil
	}
	var useless []string
	for _, name := range engineFlags {
		if set(name) {
			useless = append(useless, "--"+name)
		}
	}
	if len(useless) == 0 {
		return nil
	}
	return &usageError{fmt.Errorf("%s: only for Terraform code; %s", strings.Join(useless, ", "), why)}
}

// compiled is a source that is ready to be written out.
type compiled struct {
	state   *engine.State
	report  engine.Report
	workDir string
	out     *console

	reference bool          // draw as TerraVision does
	timeout   time.Duration // for the drawing; 0 is no limit
}

// errPreviewed ends a command after --ai-preview. It is not a failure.
var errPreviewed = errors.New("only a preview was asked for")

// compile reads the source. With --ai-preview it prints the preview and returns
// errPreviewed.
func (s *sourceFlags) compile(ctx context.Context, cmd *cobra.Command) (*compiled, error) {
	workDir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("find the current folder: %w", err)
	}
	out := &console{w: cmd.ErrOrStderr(), showDebug: s.debug}
	opt := engine.OptionsFrom(os.Environ(), workDir)
	opt.Annotations, opt.Simplified = s.annotate, s.simplified
	opt.Steps.Corrections, opt.Redact = s.corrected, s.redact
	if cmd.Flags().Changed("timeout") {
		opt.Timeout = s.timeout
	}
	opt.Ingest.Engine, opt.Ingest.VarFiles, opt.Ingest.Workspace = s.engine, s.varFiles, s.workspace
	opt.Ingest.Upgrade, opt.Ingest.MockCreds, opt.Ingest.InPlace = s.upgrade, s.mockCreds, s.inPlace
	opt.Ingest.Progress, opt.Explain = out.progress, s.explain
	opt.Ingest.Parallel, opt.GroupBy = s.parallel, s.groupBy
	opt.AI = engine.AIOptions{
		Backend: s.aiBackend, OllamaHost: s.ollamaHost, OllamaModel: s.ollamaModel, Strict: s.aiStrict, Preview: s.aiPreview,
	}
	if s.debug {
		opt.DebugDir, opt.DebugUnredacted, opt.Ingest.Output = workDir, s.debugUnredacted, out
		opt.AI.Reply = func(text string) { _, _ = out.Write([]byte(text)) }
	}

	source := s.source
	if s.planFile != "" && source == "." {
		source = workDir // the engine takes "." for a forgotten --source, as TerraVision does
	}
	start := time.Now()
	st, report, err := engine.Compile(ctx, engine.Input{
		Source: source, PlanFile: s.planFile, GraphFile: s.graphFile, Stack: s.stack, StackPlans: s.stackPlans, StackMap: s.stackMap,
	}, opt)
	for _, message := range report.Messages(s.debug) {
		out.warn(message)
	}
	out.debugf("read a %s in %s, engine %q", report.Kind, time.Since(start).Round(time.Millisecond), report.Engine)
	switch {
	case report.DebugFile == "":
	case s.debugUnredacted:
		out.note(report.DebugFile + " has all values of the plan in clear, passwords included; do not share it")
	case report.Redact == engine.RedactStrict:
		out.note(report.DebugFile + " has names and links, and almost no values; the diagram that it draws can differ in what depends on them")
	default:
		out.note(report.DebugFile + " has the secrets hidden that the plan marks or their names give away; look into it before you share it")
	}
	if s.debug && report.DebugFile == "" && (report.Kind == engine.KindGraph || report.Kind == engine.KindReplay) {
		out.debugf("no tfdata.json is written for a %s, only for Terraform code and plan files", report.Kind)
	}
	if err != nil {
		return nil, err
	}
	out.debugf("%d nodes, %d links, provider %q, %s", st.Graph.Len(), st.Graph.EdgeCount(), st.Provider(),
		map[bool]string{true: "placeholder credentials", false: "no placeholder credentials"}[report.MockCreds])
	if changed := report.Corrections.Changed; len(changed) > 0 {
		out.debugf("corrected mistakes of TerraVision for this source: %s; gocasso corrections says what they are, "+
			"--compat terravision switches them off", strings.Join(changed, ", "))
	}
	if s.aiPreview {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), report.AIPreview); err != nil {
			return nil, fmt.Errorf("print preview: %w", err)
		}
		return nil, errPreviewed
	}
	return &compiled{state: st, report: report, workDir: workDir, out: out, reference: s.reference, timeout: opt.Timeout}, nil
}

// origin is what the footer names as the source.
func (s *sourceFlags) origin() string {
	if s.stack != "" {
		return s.stack
	}
	return s.source
}

// unlessPreviewed turns errPreviewed into success.
func unlessPreviewed(err error) error {
	if errors.Is(err, errPreviewed) {
		return nil
	}
	return err
}
