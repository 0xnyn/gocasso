package terragrunt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
)

const minVersion = "0.50.0"

// ErrNotFound means that Terragrunt is needed and not installed.
var ErrNotFound = errors.New("Terragrunt detected but 'terragrunt' command not found. " + //nolint:staticcheck // the reference's text
	"Install from https://terragrunt.gruntwork.io/docs/getting-started/install/")

// Result is a finished plan of one or more units.
type Result struct {
	// Plan is the plan of the unit. For several it only has resource_changes, as
	// in the reference, so what enrichment finds in the rest of a plan is missing.
	Plan *graph.Dict
	// Graph is the graph between resources, as dot.Read returns it.
	Graph *graph.Dict
	// CodePath is where the Terraform files of the unit are, or a list of such
	// folders. They are temporary; Close removes them.
	CodePath graph.Value
	// CodePaths is CodePath as a list.
	CodePaths []string
	// MockCreds says whether a unit was planned with placeholder credentials.
	MockCreds bool

	links *links
	area  *tfexec.Area
}

// Close removes the temporary files.
func (r *Result) Close() error { return r.area.Close() }

// InjectDependencies links the units in a graph that was built from the result.
//
// Upstream quirk (KW-192): this happens after the snapshots of the base graph are taken,
// and a tfdata.json is replayed from those, so a replay has no such links.
func (r *Result) InjectDependencies(g *graph.Graph) {
	if r.links != nil {
		r.links.inject(g)
	}
}

// Run is tg_initplan for a single unit and tg_run_all_plan for several. It uses
// the options as [tfexec.Run] does, with these exceptions: InPlace is an error,
// CacheDir has no use, and Workspace and Upgrade are ignored, as in the
// reference; there is a message about it.
//
// Differs from upstream in that placeholder credentials work here as well. The
// reference ignores --mockcreds for Terragrunt.
func Run(ctx context.Context, found Detection, o tfexec.Options) (_ *Result, err error) {
	if o.Notify == nil {
		o.Notify = func(string) {}
	}
	if o.Upgrade || o.Workspace != "" && o.Workspace != "default" {
		o.Notify("  WARNING: --workspace and --upgrade have no effect with Terragrunt")
	}
	program := tfexec.Engine{Name: "terragrunt", Path: tfexec.Find("terragrunt", o.Env)}
	if program.Path == "" {
		return nil, ErrNotFound
	}
	o.Dir = found.Dir
	area, err := tfexec.NewArea(o)
	if err != nil {
		return nil, fmt.Errorf("prepare a folder to plan in: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, area.Close())
		}
	}()
	s := &session{Options: o, terragrunt: program, area: area}
	if err := s.checkVersion(ctx); err != nil {
		return nil, err
	}
	units := found.Units
	if !found.Multi() {
		units = []string{found.Dir}
	}
	// The folder may be reached through a link; the copy is of the real one.
	folders := make([]string, len(units))
	for i, u := range units {
		if folders[i], err = filepath.EvalSymlinks(u); err != nil {
			return nil, err
		}
	}
	if err := s.overrideAll(folders); err != nil {
		return nil, err
	}
	r := &Result{area: area}
	var plans []unitPlan
	for _, u := range folders {
		name := unitName(area.Root(), u)
		if found.Multi() {
			o.Notify("Processing Terragrunt module: " + name)
		}
		p, err := s.planUnit(ctx, u, name)
		if err != nil {
			if found.Multi() {
				err = fmt.Errorf("module %s: %w", name, err)
			}
			return nil, err
		}
		plans = append(plans, p)
		r.CodePaths = append(r.CodePaths, p.dir)
	}
	r.MockCreds = s.mocked
	if !found.Multi() {
		r.Plan, r.Graph, r.CodePath = plans[0].plan, plans[0].graph, graph.Str(plans[0].dir)
		return r, nil
	}
	r.CodePath = graph.NewStrList(r.CodePaths...)
	r.merge(area.Root(), folders, plans, func(m string) { o.Notify("  WARNING: " + m) })
	return r, nil
}

// merge is the second half of _run_all_modules.
func (r *Result) merge(root string, units []string, plans []unitPlan, warn func(string)) {
	graphs := &graph.Map[*graph.Dict]{}
	all := graph.NewList()
	r.links = &links{source: root, dependencies: &graph.Map[dependencies]{}, changes: map[string]*graph.List{}}
	for i, p := range plans {
		prefixAddresses(p.name, p.changes)
		all.Append(p.changes.Items...)
		graphs.Set(p.name, p.graph)
		r.links.changes[p.name] = p.changes
		r.links.dependencies.Set(p.name, parseDependencies(units[i], warn))
	}
	r.Plan = &graph.Dict{}
	r.Plan.Set("resource_changes", all)
	r.Graph = mergeGraphs(graphs)
}

type session struct {
	tfexec.Options
	terragrunt tfexec.Engine
	area       *tfexec.Area
	mocked     bool
}

var versionNumber = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// checkVersion is check_terragrunt_version.
func (s *session) checkVersion(ctx context.Context) error {
	stdout, stderr, err := s.area.Run(ctx, tfexec.Command{Program: s.terragrunt, Dir: s.area.Root(), Args: []string{"--version"}, Data: true})
	if ctx.Err() != nil {
		return err
	}
	return checkVersionText(string(stdout) + string(stderr))
}

func checkVersionText(output string) error {
	m := versionNumber.FindStringSubmatch(output)
	if m == nil {
		// Some installations call themselves "latest".
		if strings.Contains(strings.ToLower(output), "latest") {
			return nil
		}
		return fmt.Errorf("Could not parse Terragrunt version from output: %s", strings.TrimSpace(output)) //nolint:staticcheck // the reference's text
	}
	for i, least := range strings.Split(minVersion, ".") {
		have, err := strconv.Atoi(m[i+1])
		if err != nil {
			return err
		}
		want, err := strconv.Atoi(least)
		if err != nil {
			return err
		}
		if have > want {
			return nil
		}
		if have < want {
			return fmt.Errorf("Terragrunt version %s is not supported. Please upgrade to v%s or later.", //nolint:revive,staticcheck // the reference's text
				strings.TrimPrefix(m[0], "v"), minVersion)
		}
	}
	return nil
}

const (
	// copiedList is the MODULE_MANIFEST_NAME of Terragrunt.
	copiedList   = ".terragrunt-module-manifest"
	overrideFile = "zz_gocasso_override.tf"
	// Unlike for plain Terraform the state stays in the working directory, so
	// that units do not share one. The copy has no state to begin with.
	overrideText = "terraform {\n  backend \"local\" {\n\n  }\n}\n"
)

// overrideAll writes the backend override into all units and those that they
// depend on: Terragrunt runs init there as well, to read outputs. It copies
// Terraform files from the folder of a unit to where it runs the engine.
//
// Differs from upstream, which writes it to direct dependencies only and then
// lets those of dependencies talk to the real backend.
func (s *session) overrideAll(units []string) error {
	done := map[string]bool{}
	warned := map[string]bool{}
	var add func(unit string) error
	add = func(unit string) error {
		if done[unit] {
			return nil
		}
		done[unit] = true
		dir, err := s.area.Copy(unit)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, overrideFile), []byte(overrideText), 0o600); err != nil {
			return err
		}
		for _, d := range dependencyDirs(unit, func(m string) {
			if !warned[m] {
				warned[m] = true
				s.Notify("  WARNING: " + m)
			}
		}) {
			if d, err = filepath.EvalSymlinks(d); err != nil {
				return err
			}
			if err := add(d); err != nil {
				return err
			}
		}
		return nil
	}
	for _, u := range units {
		if err := add(u); err != nil {
			return err
		}
	}
	return nil
}

// environment is _tg_env. Every init, also one that Terragrunt starts itself,
// takes the new backend without asking. Terragrunt uses the same engine as we
// do, since the two cannot read each other's plans; else it prefers OpenTofu. A
// binary that the user chose for Terragrunt is left alone.
//
// Differs from upstream, which replaces the user's TF_CLI_ARGS_init. And there
// one TF_DATA_DIR is shared by all units, so that each init replaces the list of
// modules of the one before; here every unit has its own, in its folder. To
// download each provider once all the same, they share a cache for the run.
func (s *session) environment() map[string]string {
	env := map[string]string{
		"TF_CLI_ARGS_init":   strings.TrimSpace(tfexec.Getenv(s.Env, "TF_CLI_ARGS_init") + " -reconfigure"),
		"TG_NON_INTERACTIVE": "true",
	}
	if tfexec.Getenv(s.Env, "TG_TF_PATH") == "" && tfexec.Getenv(s.Env, "TERRAGRUNT_TFPATH") == "" {
		env["TG_TF_PATH"] = s.Engine.Path        // from 0.73 on
		env["TERRAGRUNT_TFPATH"] = s.Engine.Path // 0.50 to 0.72
	}
	if tfexec.Getenv(s.Env, "TF_PLUGIN_CACHE_DIR") == "" {
		cache := s.area.Temp("plugins")
		if os.MkdirAll(cache, 0o700) == nil {
			env["TF_PLUGIN_CACHE_DIR"] = cache
			env["TF_PLUGIN_CACHE_MAY_BREAK_DEPENDENCY_LOCK_FILE"] = "1"
		}
	}
	return env
}

// planUnit is tg_initplan.
func (s *session) planUnit(ctx context.Context, unit, name string) (unitPlan, error) {
	p := unitPlan{name: name}
	dir, err := s.area.Copy(unit)
	if err != nil {
		return p, err
	}
	if p.dir, err = s.init(ctx, dir); err != nil {
		return p, err
	}
	planFile := s.area.Temp("tg_tfplan.bin")
	if err := s.plan(ctx, dir, p.dir, planFile); err != nil {
		return p, err
	}
	return p, s.decode(ctx, &p, planFile)
}

// init is _run_terragrunt_init. It returns the folder in Terragrunt's cache
// where the engine runs.
//
// The engine's init runs there once more, also if Terragrunt's succeeded: that
// may have been before the override was there, and then the folder remembers the
// real backend (upstream's issue #114). As the folder is its own TF_DATA_DIR,
// this also does what the reference's _sync_local_state_into_cache does.
func (s *session) init(ctx context.Context, unit string) (string, error) {
	s.Notify("Running Terragrunt Init..")
	_, stderr, initErr := s.area.Run(ctx, tfexec.Command{
		Program: s.terragrunt, Dir: unit, Args: []string{"init", "-reconfigure"}, Env: s.environment(),
	})
	if ctx.Err() != nil {
		return "", initErr
	}
	failed := func(err error, text string) error {
		return &Error{Message: "Terragrunt init failed:\n" + text + initHint(text), Err: err}
	}
	dir, err := findCacheDir(unit)
	if err != nil {
		if initErr != nil {
			return "", failed(initErr, string(stderr))
		}
		return "", errors.New(string(s.area.RealPaths([]byte(err.Error()))))
	}
	// Terragrunt downloads a remote source straight into its cache.
	override := filepath.Join(dir, overrideFile)
	if _, err := os.Stat(override); err != nil {
		if err := os.WriteFile(override, []byte(overrideText), 0o600); err != nil {
			return "", err
		}
	}
	_, more, err := s.area.Run(ctx, tfexec.Command{
		Program: s.Engine, Dir: dir, Args: []string{"init", "-reconfigure", "-input=false", "-no-color"}, Env: s.environment(),
	})
	if err != nil {
		return "", failed(err, string(stderr)+string(more))
	}
	return dir, nil
}

// plan is _run_terragrunt_plan, with a second try with placeholder credentials.
// It goes through Terragrunt, which passes the inputs, with mock_outputs for
// what is not deployed.
func (s *session) plan(ctx context.Context, unit, dir, planFile string) error {
	s.Notify("Generating Terragrunt Plan..")
	args := []string{"plan", "-refresh=false", "-input=false"}
	for _, f := range s.VarFiles {
		// Differs from upstream, which passes a relative path on to a program
		// that runs in another folder.
		if !filepath.IsAbs(f) {
			f = filepath.Join(s.WorkDir, f)
		}
		args = append(args, "-var-file", f)
	}
	args = append(args, "-out", planFile)
	unprepared := false // there are no placeholder credentials for this
	try := func(mock bool) ([]byte, error) {
		if mock {
			if err := s.mock(unit, dir); err != nil {
				unprepared = true
				return nil, err
			}
			s.mocked = true
		}
		_, stderr, err := s.area.Run(ctx, tfexec.Command{
			Program: s.terragrunt, Dir: unit, Args: args, Env: s.environment(), MockCreds: mock,
		})
		return stderr, err
	}
	stderr, err := try(s.MockCreds)
	mocked := s.MockCreds
	if err != nil && !mocked && ctx.Err() == nil && tfexec.IsCredentialError(err) && tfexec.HasPlaceholders(dir) {
		mocked = true
		s.Notify("No usable cloud credentials for this plan. Trying again with placeholder credentials: " +
			"the diagram will come from the code alone (--mockcreds)...")
		stderr, err = try(true)
	}
	if err == nil || ctx.Err() != nil || unprepared {
		return err
	}
	text := string(stderr)
	if hint := tfexec.MockHint(dir, err); hint != "" && (mocked || !tfexec.HasPlaceholders(dir)) {
		text += "\nHint: " + hint
	}
	if strings.Contains(text, "mock_outputs") || strings.Contains(strings.ToLower(text), "dependency") {
		text += "\nHint: If this module has dependencies on undeployed modules, " +
			"ensure mock_outputs are configured in the dependency blocks."
	}
	return &Error{Message: "Terragrunt plan failed:\n" + text, Err: err}
}

// mock adds provider blocks with placeholder credentials to the override, in the
// cache and in the unit, from where Terragrunt copies it again.
func (s *session) mock(unit, dir string) error {
	mocks, err := s.area.MockBlocks(dir, func(m string) {
		s.Notify("  WARNING: " + string(s.area.RealPaths([]byte(m))))
	})
	if err != nil {
		return err
	}
	for _, d := range []string{unit, dir} {
		if err := os.WriteFile(filepath.Join(d, overrideFile), []byte(overrideText+"\n"+mocks), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// decode is _decode_tg_plan. It runs the engine itself in Terragrunt's cache:
// Terragrunt might fetch the source anew.
func (s *session) decode(ctx context.Context, p *unitPlan, planFile string) error {
	run := func(what string, args ...string) ([]byte, error) {
		stdout, stderr, err := s.area.Run(ctx, tfexec.Command{Program: s.Engine, Dir: p.dir, Args: args, Env: s.environment(), Data: true})
		if err != nil && ctx.Err() == nil {
			title := strings.ToUpper(s.Engine.Name[:1]) + s.Engine.Name[1:]
			err = &Error{Message: title + " " + what + " failed:\n" + string(stderr), Err: err}
		}
		return stdout, err
	}
	data, err := run("show", "show", "-json", "-no-color", planFile)
	if err != nil {
		return err
	}
	if p.plan, err = plan.Decode(data); err != nil {
		return err
	}
	if p.changes = p.plan.GetList("resource_changes"); p.changes == nil {
		p.changes = graph.NewList()
	}
	if data, err = run("graph", "graph", "-type=plan"); err != nil {
		return err
	}
	if data, err = dot.ResourceGraph(data); err != nil {
		return err
	}
	p.graph, err = dot.Read(data)
	return err
}

// Error is a failure of Terragrunt or of the engine under it. The message has
// what they printed, and often a hint. Err is an [*tfexec.Error].
type Error struct {
	Message string
	Err     error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

// findCacheDir is _find_terragrunt_cache_dir: where in .terragrunt-cache the
// engine runs. For a source with a //subfolder that is the subfolder.
//
// Terragrunt leaves a list of the files that it copies there from the unit. A
// version without that list has the folder with a backend.tf or provider.tf that it
// has generated, else the first <hash>/<hash>.
//
// Differs from upstream, which only knows the last two and so takes the folder
// above for a source with a //subfolder and nothing generated: the engine does
// not run there, and placeholder credentials have no effect. The reference may
// also find a folder of an earlier run; the copy starts without any.
func findCacheDir(unit string) (string, error) {
	root := filepath.Join(unit, cacheName)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return "", fmt.Errorf("No %s found in %s. Ensure terragrunt init ran successfully.", cacheName, unit) //nolint:revive,staticcheck // the reference's text
	}
	copied, found := "", ""
	walk(root, func(dir string, files map[string]bool) {
		if copied == "" && files[copiedList] {
			copied = dir
		}
		for _, name := range []string{"backend.tf", "provider.tf"} {
			if found != "" || !files[name] {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // generated by Terragrunt
			if err != nil {
				continue
			}
			head := []rune(string(data[:min(len(data), 800)]))
			if strings.Contains(string(head[:min(len(head), 200)]), "Terragrunt") {
				found = dir
			}
		}
	}, ".terraform")
	if copied != "" {
		return copied, nil
	}
	if found != "" {
		return found, nil
	}
	first, err := filepath.Glob(filepath.Join(escapeGlob(root), "*", "*"))
	if err != nil {
		return "", err
	}
	for _, dir := range first {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("No cache subdirectory found in %s. Ensure terragrunt init ran successfully.", root) //nolint:revive,staticcheck // the reference's text
}

func escapeGlob(dir string) string {
	if filepath.Separator == '\\' {
		return dir
	}
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(dir)
}

// initHint is _get_init_error_hint, without its advice to delete the cache: the
// copy never has an old one.
func initHint(stderr string) string {
	has := func(s string) bool { return strings.Contains(stderr, s) }
	switch {
	case has("find_in_parent_folders"):
		return "\nHint: Terragrunt uses find_in_parent_folders() to locate config " +
			"files (e.g., root.hcl, account.hcl) in parent directories. " +
			"Make sure --source points to a path where parent directories " +
			"are accessible. If using Docker, mount the entire infrastructure " +
			"repo root (not just a subdirectory) so that parent HCL files " +
			"are reachable."
	case has("Could not download module"), has("Module not found"):
		return "\nHint: Check that the module source URL is accessible and credentials are configured."
	case has("error downloading"), has("unable to fork"):
		return "\nHint: Failed to download a module source. If using Docker, " +
			"ensure SSH keys and git are available inside the container " +
			"(e.g., mount ~/.ssh). For HTTPS sources, ensure credentials " +
			"are configured."
	}
	return ""
}
