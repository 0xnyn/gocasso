package getter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Getter fetches sources into a cache.
type Getter struct {
	// CacheDir is the folder of the cache. It is made if it is not there.
	CacheDir string
	// Client is used for registries and archives; nil is one with the proxy
	// settings of the environment and no timeout of its own.
	Client *http.Client
	// Clone clones a git repository into an empty folder. nil runs git.
	Clone func(ctx context.Context, url, ref, dir string) error
	// Getenv finds the tokens of private registries, TF_TOKEN_<host>. nil finds
	// none.
	Getenv func(string) string
	// Exact corrects the cache (KW-73): its folders are told apart by version and
	// ref too, and what can have changed since is fetched again after a day.
	// Without it, whatever was fetched first is used forever.
	Exact bool
	// ExactAddresses corrects how addresses are read (KW-185), and Releases how the
	// version of a registry module is chosen (KW-186).
	ExactAddresses, Releases bool
	// ByGrammar corrects which kind of address a source is (KW-211): by its form, as
	// Terraform does it. Without it, a Git host with an unusual ending is looked up
	// in the public registry.
	ByGrammar bool
	// Log takes the messages of the reference, one line each, and Warn those that
	// are warnings. Both may be nil.
	Log, Warn func(string)
}

// Request is a source to fetch.
type Request struct {
	// Source is a module source or the URL of a configuration.
	Source string
	// Call is the name of the module call, "main" for a configuration.
	Call string
	// Version is the version constraint of the call, or "".
	Version string
	// Local is the folder that terraform init has put the module in, or "".
	Local string
}

func (g *Getter) log(format string, args ...any) {
	if g.Log != nil {
		g.Log(fmt.Sprintf(format, args...))
	}
}

func (g *Getter) warn(format string, args ...any) {
	if g.Warn != nil {
		g.Warn(fmt.Sprintf(format, args...))
	}
}

func (g *Getter) httpClient() *http.Client {
	if g.Client != nil {
		return g.Client
	}
	return &http.Client{}
}

// Get is clone_files: it returns the folder with the source, in the cache.
//
// A module that terraform init has downloaded is copied into the cache, where
// its path tells the name of the call. Otherwise a folder that is in the cache
// already is used as it is, however old. Only then the network is used.
//
// Upstream quirk (KW-73): so the cache is never refreshed, and does not know
// one version from another; see [Getter].Exact.
//
// Differs from upstream, which asks the registry first even if it needs nothing
// from it, and prefers the cache to what terraform init has. So here a run
// works offline, and with the version that Terraform uses.
func (g *Getter) Get(ctx context.Context, req Request) (string, error) {
	// A source like this is not one of a registry either, but the reference
	// asks, and with that gives a path or an expression away.
	if strings.HasPrefix(req.Source, ".") || strings.HasPrefix(req.Source, "/") || strings.Contains(req.Source, "${") {
		return "", fmt.Errorf("module source %q is not a folder that exists and not an address", req.Source)
	}
	if req.Call == "" || strings.ContainsAny(req.Call, `/\`) {
		return "", fmt.Errorf("%q cannot be the name of a module", req.Call)
	}
	kind, at := g.locate(req.Source)
	if g.ByGrammar {
		var err error
		if kind, at, err = g.classify(req.Source); err != nil {
			return "", err
		}
	}
	subfolder, err := safeSubfolder(at.subfolder, req.Source)
	if err != nil {
		return "", err
	}
	name := cacheName(req.Source)
	if g.Exact {
		named := req
		if g.ExactAddresses && kind == kindArchive {
			named.Source = beforeQuery(req.Source) // the rest can be a signature, which changes
		}
		if g.ByGrammar && kind == kindGit && !onForge(req.Source) {
			named.Source = "git::" + at.url
		}
		name = exactName(kind, at, named)
	}
	dir := filepath.Join(g.CacheDir, name) + ";" + req.Call + ";"

	if isDir(req.Local) {
		g.log("  Using Terraform-cached module for '%s': %s", req.Call, req.Local)
		return filepath.Join(dir, subfolder), g.adopt(req.Local, subfolder, dir)
	}
	if g.Exact {
		return g.fetchExact(ctx, kind, at, req, dir, subfolder)
	}
	if _, err := os.Stat(dir); err == nil {
		g.log("  Skipping download of module %s, found existing folder in module cache", name)
		// Upstream quirk (KW-185): if the module has a folder named like the call, a
		// cached module is that folder, but a new one is not.
		if inner := filepath.Join(dir, req.Call); subfolder == "" && req.Call != "main" && isDir(inner) {
			return inner, nil
		}
		return filepath.Join(dir, subfolder), nil
	}

	return g.fetch(ctx, kind, at, req, dir, subfolder)
}

// fetch gets a source over the network into dir and returns the folder in it.
func (g *Getter) fetch(ctx context.Context, kind kind, at location, req Request, dir, subfolder string) (_ string, err error) {
	if req.Call != "main" {
		shown := req.Source
		if g.ExactAddresses && kind == kindArchive {
			shown = beforeQuery(shown) // a signature is a secret
		}
		g.log("  Processing External Module named '%s': %s", req.Call, shown)
	}
	if kind == kindRegistry {
		if at, err = g.lookUp(ctx, at, req.Version); err != nil {
			return "", err
		}
		if subfolder, err = safeSubfolder(at.subfolder, req.Source); err != nil {
			return "", err
		}
	}
	if err := checkRef(at.ref, req.Source); err != nil {
		return "", err
	}
	err = g.replace(dir, func(tmp string) error {
		if kind == kindArchive || (!g.ExactAddresses || kind != kindGit) && isArchive(at.url) {
			return g.download(ctx, at.url, tmp)
		}
		clone := g.Clone
		if clone == nil {
			clone = runGit
		}
		return clone(ctx, at.url, at.ref, tmp)
	})
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, subfolder), nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// replace fills a new folder and then puts it in the place of dir, so that no
// run finds half a module.
func (g *Getter) replace(dir string, fill func(tmp string) error) error {
	if err := os.MkdirAll(g.CacheDir, 0o750); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(g.CacheDir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // nothing is left there after success
	content := filepath.Join(tmp, "new")
	if err := os.Mkdir(content, 0o750); err != nil {
		return err
	}
	if err := fill(content); err != nil {
		return err
	}
	if err := os.Rename(dir, filepath.Join(tmp, "old")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(content, dir)
}

// adopt copies what terraform init has downloaded into the cache, unless the
// same is there.
//
// Differs from upstream: Terraform names the subfolder of a package, and so do
// we, but the whole package is copied. A module in a subfolder often refers to
// its neighbours.
func (g *Getter) adopt(local, subfolder, dir string) error {
	from, to := local, subfolder
	if root, ok := strings.CutSuffix(filepath.ToSlash(local), "/"+subfolder); ok && subfolder != "" {
		from, to = filepath.FromSlash(root), ""
	}
	if same, err := sameTree(from, filepath.Join(dir, to)); err != nil || same {
		return err
	}
	return g.replace(dir, func(tmp string) error {
		return copyTree(from, filepath.Join(tmp, to), 0)
	})
}

// maxDepth ends the copying of folders that link to themselves.
const maxDepth = 64

// copyTree copies files and folders, and what links lead to, but no .git.
func copyTree(from, to string, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("copy %s: folders are nested too deep", from)
	}
	if err := os.MkdirAll(to, 0o750); err != nil {
		return err
	}
	entries, err := moduleEntries(from)
	if err != nil {
		return err
	}
	for _, name := range entries {
		source, target := filepath.Join(from, name), filepath.Join(to, name)
		if isDir(source) {
			err = copyTree(source, target, depth+1)
		} else {
			err = copyFile(source, target)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(filepath.Clean(from))
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(filepath.Clean(to), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// moduleEntries returns the names in a folder that matter: no .git, and nothing
// that is neither a file nor a folder.
func moduleEntries(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		info, err := os.Stat(filepath.Join(dir, entry.Name()))
		if entry.Name() == ".git" || err != nil || !info.IsDir() && !info.Mode().IsRegular() {
			continue
		}
		names = append(names, entry.Name())
	}
	return names, nil
}

// sameTree reports whether copyTree would change nothing.
func sameTree(from, to string) (bool, error) {
	if !isDir(to) {
		return false, nil
	}
	names, err := moduleEntries(from)
	if err != nil {
		return false, err
	}
	there, err := moduleEntries(to)
	if err != nil || strings.Join(names, "/") != strings.Join(there, "/") {
		return false, err
	}
	for _, name := range names {
		source, target := filepath.Join(from, name), filepath.Join(to, name)
		same := false
		if isDir(source) {
			same, err = sameTree(source, target)
		} else {
			same, err = sameFile(source, target)
		}
		if err != nil || !same {
			return false, err
		}
	}
	return true, nil
}

func sameFile(a, b string) (bool, error) {
	if isDir(b) {
		return false, nil
	}
	x, err := os.ReadFile(filepath.Clean(a))
	if err != nil {
		return false, err
	}
	y, err := os.ReadFile(filepath.Clean(b))
	return string(x) == string(y), err
}

// commitHash is what git clone --branch does not take.
var commitHash = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// runGit clones with all history, as the reference does, with whatever access
// the user's git has.
//
// Differs from upstream: a commit as the ref works.
func runGit(ctx context.Context, url, ref, dir string) error {
	args := []string{"clone", "--quiet"}
	if ref != "" {
		args = append(args, "--branch="+ref)
	}
	err := git(ctx, append(args, "--", url, dir)...)
	if err == nil || !commitHash.MatchString(ref) {
		return err
	}
	if git(ctx, "clone", "--quiet", "--", url, dir) != nil {
		return err // the first says what is wrong with the ref
	}
	return git(ctx, "-C", dir, "checkout", "--quiet", "--detach", ref)
}

func git(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // G204: refs and URLs cannot pass as options, see checkRef and "--"
	// Not ext::, which runs any program.
	cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL=file:git:http:https:ssh")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Without the arguments: a URL can hold a password.
		return fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
