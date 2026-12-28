package tfexec

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// Area is a private copy of a folder in which other programs than a plain
// engine can run: Terragrunt, for package terragrunt. See [Run] for what the
// copy guarantees.
type Area struct {
	options Options
	work    *workArea
	// signIn stands for Azure's from the first MockBlocks that needs it, and
	// azureDir is the folder that was for.
	signIn   *AzureSignIn
	azureDir string
}

// NewArea copies the folder o.Dir. Of the options it uses Env, WorkDir, TempDir,
// MaxCopy, Grace and Debug. It writes no backend override. InPlace is an error.
func NewArea(o Options) (*Area, error) {
	if o.Env == nil {
		return nil, errors.New("tfexec: Options need an environment")
	}
	if o.InPlace {
		return nil, errors.New("running in place is not possible with Terragrunt")
	}
	root, err := physicalDir(o.Dir, o.WorkDir)
	if err != nil {
		return nil, err
	}
	w, err := newWorkArea(&o, root, false)
	if err != nil {
		return nil, err
	}
	return &Area{options: o, work: w}, nil
}

// Close removes the area.
func (a *Area) Close() error { return errors.Join(a.closeSignIn(), a.work.close()) }

func (a *Area) closeSignIn() error {
	if a.signIn == nil {
		return nil
	}
	err := a.signIn.Close()
	a.signIn = nil
	return err
}

// Root is the real folder, absolute and without symbolic links, and Dir its
// copy.
func (a *Area) Root() string { return a.work.root }

// Dir is the copy of Root.
func (a *Area) Dir() string { return a.work.dir }

// Copy also copies another folder, given by its real path, and returns the path
// of the copy.
func (a *Area) Copy(dir string) (string, error) {
	dir, err := physicalDir(dir, a.work.root)
	if err != nil {
		return "", err
	}
	return a.work.overlay.inside(dir), a.work.overlay.copyDir(dir)
}

// Temp returns a path for a file outside of all copies.
func (a *Area) Temp(name string) string { return filepath.Join(a.work.base, name) }

// RealPaths replaces the paths of copies by the real ones.
func (a *Area) RealPaths(data []byte) []byte { return a.work.overlay.realPaths(data) }

// Command is one run of a program in an area.
type Command struct {
	Program Engine
	Dir     string
	Args    []string
	// Env is laid over the user's environment.
	Env map[string]string
	// MockCreds hides the user's cloud credentials. For Azure code, call
	// [Area.MockBlocks] first.
	MockCreds bool
	// Data says that standard output is data and not for people.
	Data bool
}

// Run runs a command with the environment for engines (see [Options].Env). Paths
// in the output are real ones. A failure is an [*Error].
func (a *Area) Run(ctx context.Context, c Command) (stdout, stderr []byte, err error) {
	env := newEnvironment(a.options.Env).forEngine("", a.options.Debug != nil)
	if c.MockCreds {
		if a.signIn != nil {
			env = newEnvironment(a.signIn.Env(env.list(), a.azureDir))
		}
		env = env.withMockCredentials()
	}
	for k, v := range c.Env {
		env.set(k, v)
	}
	r := runner{
		engine: c.Program, dir: c.Dir, env: env, grace: a.options.Grace, stream: a.options.Debug, clean: a.RealPaths,
	}
	return r.run(ctx, !c.Data, c.Args...)
}

// Find returns the path of a program in the PATH of an environment, or "".
func Find(name string, environ []string) string {
	return lookPath(name, newEnvironment(environ))
}

// Getenv looks up a variable in an environment.
func Getenv(environ []string, name string) string { return newEnvironment(environ).get(name) }

// MockBlocks returns provider blocks with placeholder credentials for the code
// in a folder in which init has run; see [Options].MockCreds. It is empty if
// there is no provider that takes them. The blocks for Azure work until the next
// call or Close. warn must not be nil.
func (a *Area) MockBlocks(dir string, warn func(string)) (string, error) {
	if err := a.closeSignIn(); err != nil {
		return "", err
	}
	blocks, signIn, err := mockProviders(dir, warn)
	a.signIn, a.azureDir = signIn, dir
	return blocks, err
}

// MockHint says why a command with placeholder credentials failed, if that is
// because of what they cannot do, and what to do about it; else it is "". dir is
// the folder in which init has run.
func MockHint(dir string, err error) string {
	var e *Error
	if !errors.As(err, &e) {
		return ""
	}
	output := e.Stderr + e.Stdout
	hint := dataSourceHint(output)
	if missing := withoutPlaceholders(dir); len(missing) > 0 && isCredentialError(output) {
		hint = strings.TrimSpace(hint + "\n" + notCoveredText(missing))
	}
	return hint
}

// HasPlaceholders reports whether placeholder credentials can help the code in a
// folder in which init has run: it uses no provider for which there are none.
func HasPlaceholders(dir string) bool { return len(withoutPlaceholders(dir)) == 0 }

// IsCredentialError reports whether a command failed for lack of usable cloud
// credentials.
func IsCredentialError(err error) bool {
	var e *Error
	return errors.As(err, &e) && isCredentialError(e.Stderr+e.Stdout)
}
