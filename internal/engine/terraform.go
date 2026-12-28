package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
	"github.com/0xnyn/gocasso/internal/ingest/source"
	"github.com/0xnyn/gocasso/internal/ingest/source/getter"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
	"github.com/0xnyn/gocasso/internal/overlay"
)

// IngestOptions say how to plan and read Terraform code.
type IngestOptions struct {
	// Env is the user's environment, as from os.Environ. Terraform code needs it:
	// the engine runs with it, and it has the PATH, tokens and TF_VAR_ variables.
	Env []string
	// Engine is auto, terraform or tofu (--engine). "" is what the environment
	// says; see [tfexec.Select].
	Engine string
	// VarFiles, Workspace, Upgrade and MockCreds are the options --varfile,
	// --workspace, --upgrade and --mockcreds. Relative files start from
	// Options.Steps.WorkDir.
	VarFiles  []string
	Workspace string
	Upgrade   bool
	MockCreds bool
	// Parallel is how many units of a stack are planned at once; less than 1 is 1.
	Parallel int
	// InPlace plans in the user's folder and not in a copy.
	InPlace bool
	// CacheDir is a folder of gocasso's own for downloaded modules, lock files and
	// the journal of runs in place. Without it, modules that are not on disk are
	// an error.
	CacheDir string
	// HomeDir is the user's home folder; see [source.Options].
	HomeDir string
	// Progress takes messages for people about what happens, Output all that the
	// engine prints (--debug). Both may be nil.
	Progress func(string)
	Output   io.Writer
}

// defaultTimeoutMinutes is the reference's limit.
const defaultTimeoutMinutes = 20

// LimitsFrom reads the run limits from an environment: GOCASSO_TIMEOUT_MINUTES
// or TV_TIMEOUT_MINUTES, for Options.Timeout, and GOCASSO_MAX_NODES or
// TV_MAX_NODES, for Options.Steps.MaxNodes. 0 is no limit. What is no limit
// counts as not set, as in the reference; [ReadLimits] says what is wrong with it.
func LimitsFrom(environ []string) (timeout time.Duration, maxNodes int) {
	timeout, limits, _ := ReadLimits(environ)
	return timeout, limits.Nodes
}

// limitNames are the settings for limits, without GOCASSO_ or TV_.
func limitNames() []string {
	return []string{"TIMEOUT_MINUTES", "MAX_NODES", "MAX_EDGES", "MAX_DEPTH", "MAX_ADDRESS", "MAX_INPUT_MB"}
}

// ReadLimits returns all limits that an environment sets, and the defaults for
// the others, with an error that names each setting that is not a number from 0
// up. What it returns besides is usable all the same.
func ReadLimits(environ []string) (timeout time.Duration, limits graph.Limits, err error) {
	var wrong []error
	number := func(name string, otherwise float64) float64 {
		for _, prefix := range []string{"GOCASSO_", "TV_"} {
			text := strings.TrimSpace(tfexec.Getenv(environ, prefix+name))
			if text == "" {
				continue
			}
			n, err := limit(text)
			if err == nil {
				return n
			}
			wrong = append(wrong, fmt.Errorf("%s %w", prefix+name, err))
		}
		return otherwise
	}
	most := graph.DefaultLimits()
	minutes := number("TIMEOUT_MINUTES", defaultTimeoutMinutes)
	limits = graph.Limits{
		Nodes: int(number("MAX_NODES", float64(most.Nodes))), Edges: int(number("MAX_EDGES", float64(most.Edges))),
		Depth: int(number("MAX_DEPTH", float64(most.Depth))), Address: int(number("MAX_ADDRESS", float64(most.Address))),
		Bytes: int64(number("MAX_INPUT_MB", float64(most.Bytes>>20)) * (1 << 20)),
	}
	return time.Duration(minutes * float64(time.Minute)), limits, errors.Join(wrong...)
}

// limit reads the value of a setting. The error continues a sentence that starts
// with its name.
func limit(text string) (float64, error) {
	n, err := strconv.ParseFloat(text, 64)
	switch {
	case err != nil || math.IsNaN(n) || math.Abs(n) >= 1e9:
		return 0, fmt.Errorf("must be a number, not %q", text)
	case n < 0:
		return 0, fmt.Errorf("must not be negative, but is %s; 0 is no limit", text)
	}
	return n, nil
}

// compileCode is compile_tfdata for Terraform and Terragrunt code and for plan
// files.
func compileCode(ctx context.Context, in Input, opt Options, ai *advisor, report *Report) (*enrich.State, error) {
	c := compiler{Options: opt, report: report}
	if c.Ingest.Progress == nil {
		c.Ingest.Progress = func(string) {}
	}
	if c.Steps.WorkDir == "" {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		c.Steps.WorkDir = dir
	}
	if c.Steps.TFVars == nil {
		c.Steps.TFVars = enrich.TFVarsFrom(c.Ingest.Env)
	}
	c.Steps.Debug = c.Steps.Debug || c.DebugDir != ""
	c.Steps.Replay = false
	defer func() {
		if c.close != nil {
			if err := c.close(); err != nil {
				report.warn("could not clean up: " + err.Error())
			}
		}
	}()

	units, err := c.stackSource(in)
	if err != nil {
		return nil, err
	}
	if units != "" {
		return c.stack(ctx, units, in, ai)
	}
	st, err := c.ingest(ctx, in)
	if st != nil {
		// Before the dump, and whatever ingest says: a mode that cannot be read must not
		// end in a dump with more than the user wants to see.
		if modeErr := c.redaction(st, append([]string{c.sourceDir}, c.codeDirs...)...); modeErr != nil {
			return nil, errors.Join(err, modeErr)
		}
	}
	// Also what there is after an error, to look into it.
	if c.DebugDir != "" && st != nil {
		file, dumpErr := build.DebugDump(st, c.DebugDir, c.dumpRedactor(st))
		if dumpErr != nil && err == nil {
			return nil, dumpErr
		}
		report.DebugFile = file
	}
	if err != nil {
		return nil, err
	}
	if err := c.limits().Check(st.Graph); err != nil {
		return nil, graph.Named(in.Source, err)
	}
	if err := st.DetectProvider(); errors.Is(err, graph.ErrNoProvider) {
		return nil, fmt.Errorf("there is nothing to draw: %w", err)
	} else if err != nil {
		return nil, fmt.Errorf("Failed to detect cloud provider: %w", err) //nolint:staticcheck // the reference's text
	}
	if err := enrichState(ctx, st, c.Options, report, 0); err != nil {
		return nil, err
	}
	// Suggestions that an earlier run saved are where that run was started, or with
	// the code.
	if err := finish(ctx, st, c.Options, ai, c.sourceDir, append([]string{c.Steps.WorkDir}, c.codeDirs...)); err != nil {
		return nil, err
	}
	return st, nil
}

type compiler struct {
	Options
	report *Report
	close  func() error // removes temporary files, once all is done

	sourceDir string   // the folder with the code, for the README in it
	codeDirs  []string // the folders with the root modules

	// notUsed is set if an annotation file was left out for its version (KW-39),
	// and textsKept if TerraVision had changed a title or label (KW-153).
	notUsed, textsKept bool
}

func (c *compiler) path(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(c.Steps.WorkDir, p)
}

// ingest makes the state that enrichment starts from. With an error it returns
// what there is so far, or nil.
func (c *compiler) ingest(ctx context.Context, in Input) (*enrich.State, error) {
	if c.report.Kind == KindPlan {
		return c.planFiles(ctx, in)
	}
	dir, url, err := c.fetch(ctx, in.Source)
	if err != nil {
		return nil, err
	}
	c.sourceDir = dir
	if !url { // the reference does not look for Terragrunt in a repository
		found, err := terragrunt.Detect(dir)
		if err != nil {
			return nil, err
		}
		if found.Terragrunt {
			return c.terragrunt(ctx, found)
		}
	}
	// The reference plans first and finds out then.
	if err := checkCode(dir, in.Source, c.Steps.Corrections.Has(enrich.KW190)); err != nil {
		return nil, err
	}
	return c.terraform(ctx, dir, url)
}

// checkCode returns an error for a folder without Terraform files. Those in JSON
// and those of OpenTofu alone only count if they are read, which is a correction
// (KW-190).
func checkCode(dir, name string, all bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read source: %w", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(strings.ToLower(e.Name()), ".tf") || all && slices.ContainsFunc([]string{".tf.json", ".tofu", ".tofu.json"},
			func(ending string) bool { return strings.HasSuffix(e.Name(), ending) }) {
			return nil
		}
	}
	return &source.NoFilesError{Dir: name}
}

// fetch is validate_source and the first half of _prepare_source: it returns the
// folder with the code, and whether the source was a URL.
func (c *compiler) fetch(ctx context.Context, src string) (dir string, url bool, err error) {
	if strings.HasSuffix(src, ".tf") {
		return "", false, errors.New("You have passed a .tf file as source. Please pass a folder containing .tf files or a git URL.") //nolint:revive,staticcheck // the reference's text
	}
	dir = c.path(src)
	exact := c.Steps.Corrections.Has(enrich.KW211)
	repository := ""
	if exact && src != "" {
		repository = getter.LocalRepository(c.Steps.WorkDir, src)
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() && src != "" && repository == "" {
		return dir, false, nil
	}
	if info, err := os.Stat(dir); err == nil && src != "" && !info.IsDir() {
		return "", false, fmt.Errorf("%s is a file of a kind that cannot be read; --source takes a folder with Terraform code, "+
			"the address of a Git repository, or a file that ends in .json", src)
	}
	remote := graph.CheckForDomain(src) || strings.HasPrefix(src, "git::") || strings.Contains(src, "://")
	switch {
	case repository != "":
		src, remote = repository, true
	case exact:
		if remote, err = getter.IsAddress(src); err != nil {
			return "", false, fmt.Errorf("--source: %w", err)
		}
	}
	if src == "" || !remote {
		return "", false, fmt.Errorf("Source directory not found: %s", src) //nolint:staticcheck // the reference's text
	}
	g := c.getter()
	if g == nil {
		return "", false, fmt.Errorf("%s: cannot download without a cache folder", src)
	}
	// Before a long download.
	if c.Ingest.Env != nil {
		if _, err := tfexec.Select(c.Ingest.Engine, c.Ingest.Env); err != nil {
			return "", true, err
		}
	}
	dir, err = g.Get(ctx, getter.Request{Source: src, Call: "main"})
	return dir, true, err
}

func (c *compiler) getter() *getter.Getter {
	if c.Ingest.CacheDir == "" {
		return nil
	}
	return &getter.Getter{
		CacheDir: filepath.Join(c.Ingest.CacheDir, "module_cache"),
		Getenv:   func(name string) string { return tfexec.Getenv(c.Ingest.Env, name) },
		Log:      c.Ingest.Progress, Warn: c.report.warn,
		// Upstream quirk (KW-73): the cache is never refreshed.
		Exact:          c.Steps.Corrections.Has(enrich.KW73),
		ExactAddresses: c.Steps.Corrections.Has(enrich.KW185), Releases: c.Steps.Corrections.Has(enrich.KW186),
		ByGrammar: c.Steps.Corrections.Has(enrich.KW211),
	}
}

// engineOptions finds the engine and checks its version.
func (c *compiler) engineOptions(ctx context.Context, dir string) (tfexec.Options, error) {
	if c.Ingest.Env == nil {
		return tfexec.Options{}, errors.New("engine: Terraform code needs Options.Ingest.Env")
	}
	choose := tfexec.Select
	if c.Steps.Corrections.Has(enrich.KW190) { // else .tofu files are not read at all
		choose = func(choice string, environ []string) (tfexec.Engine, error) {
			return tfexec.SelectFor(dir, choice, environ)
		}
	}
	program, err := choose(c.Ingest.Engine, c.Ingest.Env)
	if err != nil {
		return tfexec.Options{}, err
	}
	version, err := tfexec.CheckVersion(ctx, program, c.Ingest.Env)
	if err != nil {
		return tfexec.Options{}, err
	}
	c.report.Engine = version.Product + " " + version.Number
	return tfexec.Options{
		Engine: program, Env: c.Ingest.Env, Dir: dir, WorkDir: c.Steps.WorkDir,
		VarFiles: c.Ingest.VarFiles, Workspace: c.Ingest.Workspace, Upgrade: c.Ingest.Upgrade,
		MockCreds: c.Ingest.MockCreds, InPlace: c.Ingest.InPlace, CacheDir: c.Ingest.CacheDir,
		Notify: c.Ingest.Progress, Debug: c.Ingest.Output,
	}, nil
}

// terraform is process_terraform_source.
func (c *compiler) terraform(ctx context.Context, dir string, url bool) (*enrich.State, error) {
	limited, cancel := withTimeout(ctx, c.Timeout)
	defer cancel()
	o, err := c.engineOptions(limited, dir)
	if err != nil {
		return nil, err
	}
	run, err := tfexec.Run(limited, o)
	if err != nil {
		return nil, err
	}
	c.close = run.Close
	c.report.MockCreds = run.MockCreds
	p, err := plan.Decode(run.PlanJSON)
	if err != nil {
		return nil, err
	}
	g, err := dot.Read(run.GraphDOT)
	if err != nil {
		return nil, err
	}
	var codePath graph.Value = graph.Str(dir)
	if url {
		codePath = graph.NewStrList(dir)
	}
	st, err := build.New(build.Input{
		Plan: p, Graph: g, CodePath: codePath, WorkDir: c.Steps.WorkDir, InitDir: run.DataDir,
		MockCreds: &run.MockCreds, Engine: o.Engine.Name, Corrections: c.Steps.Corrections,
	})
	if err == nil {
		err = makeGraph(st)
	}
	if err != nil {
		return st, err
	}
	return st, c.source(ctx, st, []string{dir}, c.Ingest.VarFiles, run.InitDir, run.DataDir)
}

// terragrunt is the branch of compile_tfdata for Terragrunt.
func (c *compiler) terragrunt(ctx context.Context, found terragrunt.Detection) (*enrich.State, error) {
	mode := "single-module"
	if found.Multi() {
		mode = fmt.Sprintf("multi-module, %d child modules", len(found.Units))
	}
	c.Ingest.Progress("Terragrunt detected (" + mode + ")")
	limited, cancel := withTimeout(ctx, c.Timeout)
	defer cancel()
	o, err := c.engineOptions(limited, found.Dir)
	if err != nil {
		return nil, err
	}
	run, err := terragrunt.Run(limited, found, o)
	if err != nil {
		return nil, err
	}
	c.close = run.Close
	c.report.MockCreds = run.MockCreds
	st, err := build.New(build.Input{
		Plan: run.Plan, Graph: run.Graph, CodePath: run.CodePath, WorkDir: c.Steps.WorkDir, Terragrunt: true,
		Engine: o.Engine.Name, Corrections: c.Steps.Corrections,
	})
	if err == nil {
		err = makeGraph(st)
	}
	if err != nil {
		return st, err
	}
	run.InjectDependencies(st.Graph)
	return st, c.source(ctx, st, run.CodePaths, c.Ingest.VarFiles, "", "")
}

// planFiles is process_pregenerated_source.
func (c *compiler) planFiles(ctx context.Context, in Input) (*enrich.State, error) {
	planFile, graphFile := c.path(in.PlanFile), c.path(in.GraphFile)
	if err := plan.CheckInputs(planFile, graphFile, in.Source); err != nil {
		return nil, err
	}
	if len(c.Ingest.VarFiles) > 0 || c.Ingest.Workspace != "" && c.Ingest.Workspace != "default" {
		c.report.warn("--varfile and --workspace have no effect with --planfile; the plan is made already")
	}
	c.Ingest.Progress("Using pre-generated plan and graph files. No Terraform commands will be executed.")
	engine := "terraform"
	if program, err := tfexec.Select(c.Ingest.Engine, c.Ingest.Env); err == nil {
		engine = program.Name
	}
	p, err := plan.LoadFileWithin(c.limits(), planFile, engine, c.report.warn)
	if err != nil {
		return nil, err
	}
	data, err := c.limits().ReadFile(graphFile)
	if err != nil {
		return nil, fmt.Errorf("read graph file: %w", err)
	}
	g, err := dot.Read(graph.UTF8(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", in.GraphFile, err)
	}
	codePath := build.CodePath(in.Source, c.Steps.WorkDir)
	c.sourceDir = codePath
	st, err := build.New(build.Input{
		Plan: p, Graph: g, CodePath: graph.Str(codePath), WorkDir: c.Steps.WorkDir, Engine: engine,
		Corrections: c.Steps.Corrections,
	})
	if err == nil {
		err = makeGraph(st)
	}
	if err == nil {
		err = c.source(ctx, st, []string{codePath}, nil, "", "")
	}
	if err == nil {
		err = build.CheckConsistency(st)
	}
	return st, err
}

// makeGraph makes the base graph. Resources that the plan deletes because their
// block is gone are left out: Terraform's graph is one of the code and does not
// have them. The reference stops there.
func makeGraph(st *enrich.State) error {
	st.PlannedResources = overlay.DrawableChanges(st.Plan)
	return build.MakeGraph(st)
}

// source parses the code and adds it to the state.
func (c *compiler) source(ctx context.Context, st *enrich.State, dirs, varFiles []string, initDir, dataDir string) error {
	c.codeDirs = dirs
	o := c.sourceOptions()
	o.WorkDir, o.VarFiles, o.Annotations = c.Steps.WorkDir, varFiles, c.Annotations
	o.InitDir, o.DataDir = initDir, dataDir
	found, err := source.Read(ctx, dirs, o)
	if err != nil {
		return err
	}
	for _, w := range found.Warnings {
		c.report.warn(w)
	}
	if err := build.AddSource(st, found.TFData); err != nil {
		return err
	}
	for _, entry := range found.Corrected {
		st.MarkCorrected(enrich.Correction(entry)) //nolint:gosec // G115: a number of an entry
	}
	if found.OtherAnnotations {
		st.MarkCorrected(enrich.KW41)
	}
	if found.Merged {
		st.MarkCorrected(enrich.KW37)
	}
	c.markAnnotations(st)
	return nil
}

// sourceOptions are those that do not depend on what is read.
func (c *compiler) sourceOptions() source.Options {
	set := c.Steps.Corrections
	o := source.Options{
		OwnAnnotations: set.Has(enrich.KW41),
		Exact: source.Exact{
			VarFileOrder: set.Has(enrich.KW69), AllSources: set.Has(enrich.KW188), NoVarBlocks: set.Has(enrich.KW189),
			AllFiles: set.Has(enrich.KW190), ModulePaths: set.Has(enrich.KW191),
			Tofu: strings.HasPrefix(c.report.Engine, "OpenTofu"),
		},
		HomeDir: c.Ingest.HomeDir, Getter: c.getter(), YAML: annot.DecodeYAML, Progress: c.Ingest.Progress,
	}
	if set.Has(enrich.KW37) {
		o.Merge = c.mergeAnnotations
	}
	if set.Has(enrich.KW39) {
		o.Accept = c.acceptAnnotations
	}
	return o
}

// markAnnotations records what the corrections of reading annotation files did.
func (c *compiler) markAnnotations(st *enrich.State) {
	if c.notUsed {
		st.MarkCorrected(enrich.KW39)
	}
	if c.textsKept {
		st.MarkCorrected(enrich.KW153)
	}
}

// acceptAnnotations is the correction of KW-39: a file of a version that gocasso
// does not know is not used, as the warning says.
func (c *compiler) acceptAnnotations(file *graph.Dict, name string) bool {
	if annot.CheckFormat(file, name, c.report.warn) {
		return true
	}
	c.notUsed = true
	return false
}

// mergeAnnotations puts the annotations of a file, called name, over others.
func (c *compiler) mergeAnnotations(source, file *graph.Dict, name string) (*graph.Dict, error) {
	if c.Steps.Corrections.Has(enrich.KW42) { // what the merge drops, step 8 cannot tell
		for _, a := range []*graph.Dict{source, file} {
			annot.CheckSections(a, c.report.warn)
		}
	}
	warn := func(message string) { c.report.warn(strings.Replace(message, "--annotate file", name, 1)) }
	merge := annot.MergeAnnotations
	if c.Steps.Corrections.Has(enrich.KW153) {
		merge = annot.MergeExact
	}
	merged, err := merge(nil, source, file, warn)
	if err != nil {
		return nil, err
	}
	if c.Steps.Corrections.Has(enrich.KW153) {
		theirs, err := annot.MergeAnnotations(nil, source, file, nil)
		c.textsKept = c.textsKept || err == nil && !graph.PyEqual(theirs, merged)
	}
	// Sizes are not among what the reference merges (KW-38).
	for _, key := range []string{"fontsize", "iconsize"} {
		for _, a := range []*graph.Dict{source, file} {
			if v := a.Get(key); v != nil {
				merged.Set(key, v)
			}
		}
	}
	return merged, nil
}
