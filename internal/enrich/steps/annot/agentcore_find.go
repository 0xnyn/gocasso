package annot

import (
	"net/netip"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// FindAgentcoreProject is find_project: the agentcore.json for a source, or "".
// It looks for agentcore/agentcore.json and agentcore.json in each source folder
// and the folders above it, up to the one with a .git, or to the root if none
// has. setting is a path to use instead, or "off", "false", "0" or "no".
//
// Relative paths start from workDir. Without one they are not looked at: unlike
// the reference, this never uses the working directory of the process.
func FindAgentcoreProject(codepath graph.Value, setting, workDir string) string {
	setting = graph.PyStrip(setting)
	switch pyLower(setting) {
	case "off", "false", "0", "no":
		return ""
	case "":
	default:
		path, ok := absolute(expandUser(setting), workDir)
		if ok && isFile(path) {
			return path
		}
		return ""
	}
	starts := []graph.Value{codepath}
	if l, ok := codepath.(*graph.List); ok {
		starts = l.Items
	}
	for _, start := range starts {
		if !graph.Truthy(start) {
			continue
		}
		folder, ok := absolute(graph.PyStr(start), workDir)
		if !ok {
			continue
		}
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			continue
		}
		folder, err := filepath.EvalSymlinks(folder)
		if err != nil {
			continue
		}
		for {
			for _, name := range []string{"agentcore/agentcore.json", "agentcore.json"} {
				if path := filepath.Join(folder, name); isFile(path) {
					return path
				}
			}
			// A file above the repository belongs to another project.
			if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil {
				break
			}
			parent := filepath.Dir(folder)
			if parent == folder {
				break
			}
			folder = parent
		}
	}
	return ""
}

func absolute(path, workDir string) (string, bool) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), true
	}
	return filepath.Join(workDir, path), workDir != ""
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// expandUser is Path.expanduser.
func expandUser(path string) string {
	if !strings.HasPrefix(path, "~") {
		return path
	}
	name, rest, _ := strings.Cut(path[1:], "/")
	home := ""
	if name == "" {
		home, _ = os.UserHomeDir() // no home: Python raises, here no file is found
	} else if u, err := user.Lookup(name); err == nil {
		home = u.HomeDir
	}
	if home == "" {
		return path
	}
	return filepath.Join(home, rest)
}

// urlHost is urllib.parse.urlparse(url).hostname, or "" for None. Where Python
// raises ValueError this raises too.
func urlHost(url string) string {
	url = strings.TrimLeftFunc(url, func(r rune) bool { return r <= ' ' })
	url = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(url)
	if scheme, rest, ok := strings.Cut(url, ":"); ok && urlScheme.MatchString(scheme) {
		url = rest
	}
	netloc, ok := strings.CutPrefix(url, "//")
	if !ok {
		return ""
	}
	if i := strings.IndexAny(netloc, "/?#"); i >= 0 {
		netloc = netloc[:i]
	}
	// Characters whose compatibility form holds one of "/?#@:".
	if strings.ContainsAny(netloc, urlLookalikes) {
		raise("the host of %s holds a character that stands for a delimiter", quoted(url))
	}
	bracketed := strings.Contains(netloc, "[")
	if bracketed != strings.Contains(netloc, "]") {
		raise("invalid IPv6 URL %s", quoted(url))
	}
	host := netloc[strings.LastIndex(netloc, "@")+1:]
	before, inside, open := strings.Cut(host, "[")
	if open {
		var port string
		host, port, _ = strings.Cut(inside, "]")
		if before != "" || port != "" && port[0] != ':' {
			raise("invalid IPv6 URL %s", quoted(url))
		}
	} else {
		host, _, _ = strings.Cut(host, ":")
	}
	if bracketed && !validBracketedHost(host) {
		raise("invalid IPv6 URL %s", quoted(url))
	}
	name, zone, hasZone := strings.Cut(host, "%")
	name = pyLower(name)
	if hasZone {
		name += "%" + zone
	}
	return name
}

var (
	urlScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*$`)
	ipFuture  = regexp.MustCompile(`^v[a-fA-F0-9]+\..+$`)
)

func validBracketedHost(host string) bool {
	if strings.HasPrefix(host, "v") {
		return ipFuture.MatchString(host)
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Is6() && strings.Count(host, "%") < 2
}

const urlLookalikes = "\u2047\u2048\u2049\u2100\u2101\u2105\u2106\u2a74\ufe13\ufe16\ufe55\ufe56\ufe5f\ufe6b\uff03\uff0f\uff1a\uff1f\uff20"
