package engine

import (
	"path/filepath"
	"runtime"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
)

// OptionsFrom returns the defaults with what a process adds to them: its
// environment, in the form of os.Environ, and its working directory. With these
// options Compile runs Terraform with that environment, credentials included.
//
// The variables for corrections are not among them, because they can be wrong:
// see [CorrectionsFrom].
func OptionsFrom(environ []string, workDir string) Options {
	opt := DefaultOptions()
	opt.Steps.WorkDir = workDir
	opt.Steps.TFVars = enrich.TFVarsFrom(environ)
	for _, name := range []string{"TV_AGENTCORE", "GOCASSO_AGENTCORE"} {
		if v := tfexec.Getenv(environ, name); v != "" {
			opt.Steps.Agentcore = v
		}
	}
	opt.Timeout, opt.Limits, _ = ReadLimits(environ) // whoever starts the program checks them
	opt.Steps.MaxNodes = opt.Limits.Nodes
	opt.Ingest.Env = environ
	opt.Ingest.HomeDir, opt.Ingest.CacheDir = userFolders(environ)
	return opt
}

// userFolders returns the user's home folder and gocasso's folder in the user's
// cache, as os.UserHomeDir and os.UserCacheDir find them. Either may be "".
func userFolders(environ []string) (home, cache string) {
	env := func(name string) string { return tfexec.Getenv(environ, name) }
	switch runtime.GOOS {
	case "windows":
		home, cache = env("USERPROFILE"), env("LocalAppData")
	case "darwin":
		if home = env("HOME"); home != "" {
			cache = filepath.Join(home, "Library", "Caches")
		}
	default:
		home, cache = env("HOME"), env("XDG_CACHE_HOME")
		if !filepath.IsAbs(cache) {
			cache = ""
		}
		if cache == "" && home != "" {
			cache = filepath.Join(home, ".cache")
		}
	}
	if cache != "" {
		cache = filepath.Join(cache, "gocasso")
	}
	return home, cache
}
