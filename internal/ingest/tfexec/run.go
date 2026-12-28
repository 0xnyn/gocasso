package tfexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/ingest/dot"
)

// Options say what to plan and how. Engine, Env and Dir are required.
type Options struct {
	Engine Engine
	// Env is the user's environment, as from os.Environ. It is required, so that
	// nobody passes on the credentials of a machine by accident.
	Env []string
	// Dir is the root module. A relative path starts from WorkDir.
	Dir string
	// WorkDir is the user's current directory, absolute. Relative VarFiles start
	// there.
	WorkDir string

	VarFiles  []string
	Workspace string // "" is "default"
	Upgrade   bool   // init -upgrade
	// MockCreds plans with placeholder credentials from the start. Otherwise they
	// are only tried if the plan fails for lack of credentials.
	MockCreds bool

	// InPlace runs in Dir itself and not in a copy. The backend override and the
	// lock file are written there for the time of the run.
	InPlace bool
	// CacheDir is a folder of gocasso's own that stays: it keeps the lock files
	// of modules that have none, and the journal of runs in place. Without it,
	// lock files are not kept and InPlace is an error.
	CacheDir string
	// TempDir is where the copy is made; "" is os.TempDir.
	TempDir string
	// MaxCopy limits how many bytes are copied; 0 is 1 GiB.
	MaxCopy int64
	// Grace is the time the engine gets to stop after a cancellation, before it
	// is killed; 0 is two seconds.
	Grace time.Duration

	// Notify takes the reference's progress messages, one at a time; Debug
	// takes everything the engine prints for people. Both may be nil.
	Notify func(string)
	Debug  io.Writer
}

// Result is a finished plan.
type Result struct {
	// PlanJSON is the output of "show -json". Paths in the overlay are replaced
	// by those of the source.
	PlanJSON []byte
	// GraphDOT is the graph between resources, in the form that "terraform graph"
	// prints it, whatever the engine; see [dot.ResourceGraph].
	GraphDOT []byte
	// MockCreds says whether the plan was made with placeholder credentials.
	MockCreds bool
	// Root is the absolute path of the root module, without symbolic links.
	Root string
	// InitDir is the folder in which init ran and DataDir its TF_DATA_DIR, with
	// the downloaded modules. Both are gone after Close, unless InitDir is Root.
	InitDir, DataDir string

	work *workArea
}

// Close removes the temporary files.
func (r *Result) Close() error { return r.work.close() }

// workArea is what a run needs on disk.
type workArea struct {
	base     string // our temporary folder
	lock     *os.File
	dir      string // where the engine runs
	root     string
	dataDir  string
	override string
	overlay  *overlay // nil if in place
	guard    *guard   // nil if not
}

func (w *workArea) close() error {
	var errs []error
	if w.guard != nil {
		errs = append(errs, w.guard.release())
		w.guard = nil
	}
	if w.lock != nil {
		errs = append(errs, w.lock.Close())
		w.lock = nil
	}
	return errors.Join(append(errs, os.RemoveAll(w.base))...)
}

const (
	tempPrefix = "gocasso-run-"
	aliveName  = "alive"
)

// newWorkArea makes the temporary folder and, if wanted, the overlay. backend
// says whether to write the file that replaces the root module's backend.
func newWorkArea(o *Options, root string, backend bool) (w *workArea, err error) {
	temp := o.TempDir
	if temp == "" {
		temp = os.TempDir()
	}
	sweep(temp)
	base, err := os.MkdirTemp(temp, tempPrefix)
	if err != nil {
		return nil, err
	}
	w = &workArea{base: base, root: root}
	defer func() {
		if err != nil {
			err = errors.Join(err, w.close())
			w = nil
		}
	}()
	if w.lock, err = lockFile(filepath.Join(base, aliveName)); err != nil {
		return w, err
	}
	// Engines print the physical path.
	if w.base, err = filepath.EvalSymlinks(base); err != nil {
		return w, err
	}
	w.dataDir = filepath.Join(w.base, "data")
	state := filepath.Join(w.base, "state")
	if o.InPlace {
		if o.CacheDir == "" {
			return w, errors.New("running in place needs a cache folder")
		}
		w.dir = root
		w.guard, w.override, err = acquire(root, filepath.Join(o.CacheDir, "in-place"), state)
		return w, err
	}
	if w.overlay, err = newOverlay(root, filepath.Join(w.base, "root"), o.MaxCopy); err != nil {
		return w, err
	}
	w.dir = w.overlay.dir
	if !backend {
		return w, nil
	}
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return w, err
	}
	w.override = filepath.Join(w.dir, overrideName(entries))
	return w, os.WriteFile(w.override, []byte(overrideBody(state)), 0o600)
}

// sweep removes the folders of runs that were killed. A live run holds a lock.
func sweep(temp string) {
	entries, err := os.ReadDir(temp)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		dir := filepath.Join(temp, e.Name())
		if _, err := os.Lstat(filepath.Join(dir, aliveName)); err != nil {
			// Perhaps a run that is just starting.
			if info, err := e.Info(); err != nil || time.Since(info.ModTime()) < time.Hour {
				continue
			}
		}
		lock, err := lockFile(filepath.Join(dir, aliveName))
		if err != nil {
			continue
		}
		_ = lock.Close()
		_ = os.RemoveAll(dir)
	}
}

// Run plans a root module: tf_initplan up to the conversion of the outputs. The
// caller closes the result once the source is parsed.
//
// All commands together end with ctx. The folder of the module is the same
// afterwards, byte for byte, also if this process is killed; with InPlace only
// after the next run. See [Options].InPlace and project/internals/ingest.md for
// the limits of that.
func Run(ctx context.Context, o Options) (_ *Result, err error) {
	if o.Env == nil || o.Engine.Path == "" {
		return nil, errors.New("tfexec: Options need an engine and an environment")
	}
	if o.Notify == nil {
		o.Notify = func(string) {}
	}
	root, err := physicalDir(o.Dir, o.WorkDir)
	if err != nil {
		return nil, err
	}
	w, err := newWorkArea(&o, root, true)
	if err != nil {
		return nil, fmt.Errorf("prepare a folder to plan in: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, w.close())
		}
	}()
	s := session{
		Options: o, work: w,
		runner: runner{
			engine: o.Engine, dir: w.dir, env: newEnvironment(o.Env).forEngine(w.dataDir, o.Debug != nil),
			grace: o.Grace, stream: o.Debug,
		},
	}
	if w.overlay != nil {
		s.clean = w.overlay.realPaths
	}
	r := &Result{Root: root, InitDir: w.dir, DataDir: w.dataDir, work: w}
	if err := s.init(ctx); err != nil {
		return nil, err
	}
	if w.overlay != nil {
		if err := w.overlay.copyLocalModules(w.dataDir); err != nil {
			return nil, fmt.Errorf("copy local modules: %w", err)
		}
	}
	if err := s.selectWorkspace(ctx); err != nil {
		return nil, err
	}
	planFile := filepath.Join(w.base, "tfplan.bin")
	if r.MockCreds, err = s.planWithFallback(ctx, planFile); err != nil {
		return nil, err
	}
	if r.PlanJSON, r.GraphDOT, err = s.decode(ctx, planFile); err != nil {
		return nil, err
	}
	if r.MockCreds {
		o.Notify("Planned with placeholder credentials: the diagram shows what the code creates, without " +
			"anything only the cloud knows (existing resources, account-specific values).")
	}
	return r, nil
}

// physicalDir returns the absolute path of a folder without symbolic links,
// which is how the engine sees it.
func physicalDir(path, workDir string) (string, error) {
	path, err := filepath.EvalSymlinks(absolute(path, workDir))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s is not a folder", path)
	}
	return path, err
}

func absolute(path, workDir string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(workDir, path)
	}
	return filepath.Clean(path)
}

// session runs the commands of one plan.
type session struct {
	Options
	runner
	work *workArea
	// signIn stands for Azure's while a plan with placeholder credentials runs.
	signIn *AzureSignIn
}

func (s *session) title() string { return strings.ToUpper(s.engine.Name[:1]) + s.engine.Name[1:] }

// init is _run_terraform_init.
func (s *session) init(ctx context.Context) error {
	s.Notify("Calling " + s.title() + "..")
	s.Notify("  Forcing temporary local backend to generate full infrastructure plan")
	args := []string{"init", "-input=false", "-no-color"}
	if hasCloudBlock(s.work.root) {
		s.Notify("  Detected Terraform Cloud block; neutralized for local plan")
	} else {
		args = append(args, "-reconfigure")
	}
	if s.Upgrade {
		args = append(args, "-upgrade")
	}
	kept := s.keptLock()
	ours := false // whether the lock file in the overlay is ours and not the user's
	lock := filepath.Join(s.work.dir, lockFileName)
	if s.work.overlay != nil && kept != "" {
		if _, err := os.Lstat(lock); errors.Is(err, fs.ErrNotExist) {
			ours = true
		}
	}
	reused := false
	if ours {
		if data, err := os.ReadFile(kept); err == nil { //nolint:gosec // in our cache
			if err := os.WriteFile(lock, data, 0o600); err != nil {
				return err
			}
			reused = true
		}
	}
	err := s.text(ctx, args...)
	if err != nil && reused && ctx.Err() == nil {
		// The code may ask for other versions by now. The file is ours, so the
		// user cannot be told to run "init -upgrade".
		if err := os.Remove(lock); err != nil {
			return err
		}
		err = s.text(ctx, args...)
	}
	if err != nil {
		return explain(err, "Cannot perform %s init using provided source. Check providers and backend config.", s.engine.Name)
	}
	if ours {
		// Without it OpenTofu downloads all providers again in the next run. It
		// is no reason to fail.
		if data, err := os.ReadFile(lock); err == nil { //nolint:gosec // in our folder
			if os.MkdirAll(filepath.Dir(kept), 0o700) == nil {
				_ = writeAtomic(kept, data)
			}
		}
	}
	return nil
}

// keptLock is where the lock file of a module without one is kept, or "".
func (s *session) keptLock() string {
	if s.CacheDir == "" {
		return ""
	}
	return filepath.Join(s.CacheDir, "locks", folderID(s.work.root)+"-"+s.engine.Name+".hcl")
}

// selectWorkspace is _select_workspace.
func (s *session) selectWorkspace(ctx context.Context) error {
	name := s.Workspace
	if name == "" {
		name = "default"
	}
	s.Notify("Initialising workspace: " + name)
	err := s.text(ctx, "workspace", "select", "-no-color", "-or-create=true", name)
	return explain(err, "Invalid output from '%s workspace select %s' command.", s.engine.Name, name)
}

func (s *session) plan(ctx context.Context, planFile string, mock bool) (output string, err error) {
	s.Notify("Generating " + s.title() + " Plan..")
	args := []string{"plan", "-refresh=false", "-input=false", "-lock=false", "-no-color"}
	for _, f := range s.VarFiles {
		args = append(args, "-var-file", absolute(f, s.WorkDir))
	}
	r := s.runner
	if mock {
		if s.signIn != nil {
			r.env = newEnvironment(s.signIn.Env(r.env.list(), s.work.dir))
		}
		r.env = r.env.withMockCredentials()
	}
	err = r.text(ctx, append(args, "-out", planFile)...)
	var e *Error
	if errors.As(err, &e) {
		output = e.Stderr + e.Stdout
	}
	return output, err
}

// planWithFallback is _plan_with_credentials_fallback. It returns whether the
// plan has placeholder credentials.
func (s *session) planWithFallback(ctx context.Context, planFile string) (bool, error) {
	mock := s.MockCreds
	defer func() {
		if s.signIn != nil {
			_ = s.signIn.Close() // its only connections were those of the plan
			s.signIn = nil
		}
	}()
	if mock {
		if err := s.enableMockCredentials(); err != nil {
			return true, err
		}
	}
	output, err := s.plan(ctx, planFile, mock)
	if err != nil && ctx.Err() == nil && !mock && isCredentialError(output) {
		if missing := withoutPlaceholders(s.work.dir); len(missing) > 0 {
			s.Notify(notCoveredText(missing))
			return false, s.planFailed(err)
		}
		s.Notify("No usable cloud credentials for this plan. Trying again with placeholder credentials: " +
			"the diagram will come from the code alone (--mockcreds)...")
		mock = true
		if err := s.enableMockCredentials(); err != nil {
			return true, err
		}
		output, err = s.plan(ctx, planFile, true)
	}
	if err == nil {
		return mock, nil
	}
	if mock {
		if hint := dataSourceHint(output); hint != "" {
			s.Notify(hint)
		}
		if missing := withoutPlaceholders(s.work.dir); len(missing) > 0 && isCredentialError(output) {
			s.Notify(notCoveredText(missing))
		}
	}
	return mock, s.planFailed(err)
}

func (s *session) planFailed(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return explain(err, "'%s plan' was not finished in the time that is allowed.", s.engine.Name)
	}
	return explain(err, "Invalid output from '%[1]s plan' command. Try using the %[1]s CLI first to check "+
		"source files have no errors. %[2]s", s.engine.Name, moduleHint)
}

// moduleHint is the reference's _MODULE_HINT, which package build has, too.
const moduleHint = "If the source is a reusable module, draw a folder that uses it instead, " +
	"such as examples/ or an environment folder; for a Git repository, add " +
	"//<folder> to the URL, e.g. https://github.com/org/repo//examples."

// enableMockCredentials is _enable_mockcreds: it adds provider blocks to our
// override file, and starts the sign-in for Azure if the code needs one.
func (s *session) enableMockCredentials() error {
	blocks, signIn, err := mockProviders(s.work.dir, func(message string) {
		s.Notify("  WARNING: " + string(s.cleaned([]byte(message))))
	})
	s.signIn = signIn
	if err != nil || blocks == "" {
		return err
	}
	f, err := os.OpenFile(s.work.override, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString("\n" + blocks)
	return errors.Join(err, f.Close())
}

func (s *session) cleaned(data []byte) []byte {
	if s.clean == nil {
		return data
	}
	return s.clean(data)
}

// decode is _decode_plan.
//
// The graph is always asked for with -type=plan, the one form that all versions
// of both engines have, and then reduced to what Terraform prints without it and
// what the reference reads. Differs from upstream with OpenTofu and Terraform
// before 1.7, whose only form is the full one: there the reference loses the
// links that run through variables, locals and outputs.
func (s *session) decode(ctx context.Context, planFile string) (planJSON, graphDOT []byte, err error) {
	s.Notify("Decoding plan..")
	if _, err := os.Stat(planFile); err != nil {
		return nil, nil, fmt.Errorf("Plan file not found at %s", planFile) //nolint:staticcheck // the reference's text
	}
	if planJSON, err = s.output(ctx, "show", "-json", "-no-color", planFile); err != nil {
		return nil, nil, explain(err, "Invalid output from '%s show' command.", s.engine.Name)
	}
	s.Notify("Analysing plan..")
	full, err := s.output(ctx, "graph", "-type=plan")
	if err != nil {
		return nil, nil, explain(err, "Invalid output from '%s graph' command. Check your TF source files "+
			"can generate a valid plan and graph", s.engine.Name)
	}
	if graphDOT, err = dot.ResourceGraph(full); err != nil {
		return nil, nil, fmt.Errorf("read the output of '%s graph': %w", s.engine.Name, err)
	}
	return planJSON, graphDOT, nil
}
