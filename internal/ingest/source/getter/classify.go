package getter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The forms of an address, as Terraform tells them apart: by their grammar, and
// not, as the reference does, by the ending of the host (KW-211).
var (
	// forcedGetter is the part before :: in git::https://...
	forcedGetter = regexp.MustCompile(`^([A-Za-z0-9]+)::(.*)$`)
	urlScheme    = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*)://`)
	// scpAddress is user@host:path, as git and ssh write it.
	scpAddress = regexp.MustCompile(`^[^/@:\s]+@[^/:\s]+:[^\s]+$`)
	// registryAddress is [host/]namespace/name/provider. The names cannot have a
	// dot in them, and the host must have one, or a port.
	registryAddress = regexp.MustCompile(`^(?:([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)+(?::\d+)?|[0-9A-Za-z-]+:\d+|localhost)/)?` +
		`[0-9A-Za-z](?:[0-9A-Za-z_-]{0,62}[0-9A-Za-z])?/[0-9A-Za-z](?:[0-9A-Za-z_-]{0,62}[0-9A-Za-z])?/[0-9a-z]{1,64}$`)
	hostFirst = regexp.MustCompile(`^[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)+(?::\d+)?/`)
)

// onForge reports whether an address is on one of the hosts whose repositories may
// be named without a protocol.
func onForge(address string) bool {
	for _, scheme := range []string{"https://", "http://"} {
		address = strings.TrimPrefix(address, scheme)
	}
	for _, host := range []string{"github.com", "gitlab.com", "bitbucket.org"} {
		if strings.HasPrefix(address, host+"/") {
			return true
		}
	}
	return false
}

// AddressError means that a source has none of the forms that can be fetched.
// Nobody was asked for it.
type AddressError struct{ Source, Reason string }

func (e *AddressError) Error() string {
	return fmt.Sprintf("%s: %s. Write git::https://host/path for a Git repository, git::ssh://git@host/path or git@host:path over SSH, "+
		"https://host/file.zip for an archive, and [host/]namespace/name/provider for a module of a registry", withoutPassword(e.Source), e.Reason)
}

var password = regexp.MustCompile(`://[^/@\s]*@`)

func withoutPassword(s string) string {
	return password.ReplaceAllString(beforeQuery(s), "://")
}

// classify corrects KW-211. It returns where to get a source from, or an
// [AddressError]. It asks no server.
func (g *Getter) classify(source string) (kind, location, error) {
	fail := func(format string, args ...any) (kind, location, error) {
		return 0, location{}, &AddressError{source, fmt.Sprintf(format, args...)}
	}
	exact := Getter{ExactAddresses: true} // the parameters, one by one
	address, _, _ := strings.Cut(source, "?")
	if m := forcedGetter.FindStringSubmatch(address); m != nil {
		switch name := strings.ToLower(m[1]); {
		case m[2] == "":
			return fail("there is no address after %s::", m[1])
		case name == "git":
			_, at := exact.locate("git::" + source[len(m[1])+2:])
			return kindGit, at, nil
		case (name == "s3" || name == "gcs" || name == "http" || name == "https") && isArchive(m[2]):
			if strings.HasPrefix(name, "http") {
				source = m[2] + strings.TrimPrefix(source, address)
			}
			_, at := exact.locate(source)
			return kindArchive, at, nil
		default:
			return fail("%s:: is not supported here, or not an archive (.zip, .tar.gz, ...)", m[1])
		}
	}
	if m := urlScheme.FindStringSubmatch(address); m != nil {
		switch scheme := strings.ToLower(m[1]); scheme {
		case "http", "https":
			if len(address) == len(m[0]) || address[len(m[0])] == '/' {
				return fail("the address has no host")
			}
			if isArchive(address) {
				_, at := exact.locate(source)
				return kindArchive, at, nil
			}
			if onForge(address) {
				kind, at := exact.locate(source)
				return kind, at, nil
			}
			fallthrough
		case "ssh", "git", "file":
			return kindGit, gitURL(source), nil
		default:
			return fail("%s:// is not a protocol of Git", m[1])
		}
	}
	base, _, _ := strings.Cut(address, "//")
	switch {
	case scpAddress.MatchString(address):
		_, at := exact.locate("git::" + source)
		return kindGit, at, nil
	case onForge(address):
		if strings.Count(base, "/") < 2 {
			return fail("the owner or the repository is missing")
		}
		_, at := exact.locate(source)
		return kindGit, at, nil
	case registryAddress.MatchString(base):
		kind, at := kindRegistry, location{url: base}
		if _, folder, ok := strings.Cut(address, "//"); ok {
			at.subfolder = folder
		}
		return kind, at, nil
	case hostFirst.MatchString(address):
		return fail("this looks like the address of a server without a protocol")
	}
	return fail("this is no folder that exists, no URL and no address of a registry")
}

// gitURL reads scheme://host/repository//folder?ref=x.
func gitURL(source string) location {
	exact := Getter{ExactAddresses: true}
	if strings.HasPrefix(source, "git://") {
		// The one protocol that locateGit does not know.
		_, at := exact.locate("git::https://" + strings.TrimPrefix(source, "git://"))
		at.url = "git://" + strings.TrimPrefix(at.url, "https://")
		return at
	}
	_, at := exact.locate("git::" + source)
	return at
}

// IsAddress reports whether a source given for a configuration, of which no
// folder exists, is to be fetched, and if not why. A name such as infra/prod/eu
// could be a module of the public registry; it is taken for a folder that is
// missing, so that no name of a folder is ever sent there.
func IsAddress(source string) (bool, error) {
	kind, at, err := (&Getter{}).classify(source)
	switch {
	case err != nil:
		if urlScheme.MatchString(source) || forcedGetter.MatchString(source) || hostFirst.MatchString(source) && !strings.HasPrefix(source, ".") {
			return false, err
		}
		return false, nil
	case kind == kindRegistry:
		return strings.Count(at.url, "/") == 3, nil
	}
	return true, nil
}

// LocalRepository returns the address of a repository in a folder on this
// machine, for a path with an optional //folder and ?ref=, or "". A relative path
// starts from workDir. A bare
// repository is always one. A folder with a .git in it is only cloned if a ref is
// asked for; else its files are used as they are.
func LocalRepository(workDir, path string) string {
	address, query, _ := strings.Cut(path, "?")
	dir, folder, inside := strings.Cut(address, "//")
	if dir == "" || urlScheme.MatchString(path) || forcedGetter.MatchString(path) {
		return ""
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(workDir, dir)
	}
	there := func(parts ...string) bool {
		_, err := os.Stat(filepath.Join(append([]string{dir}, parts...)...))
		return err == nil
	}
	bare := there("HEAD") && isDir(filepath.Join(dir, "objects")) && isDir(filepath.Join(dir, "refs"))
	if !bare && (!there(".git") || !strings.Contains(query, "ref=")) {
		return ""
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	dir = filepath.ToSlash(dir)
	if !strings.HasPrefix(dir, "/") {
		dir = "/" + dir // C:/x
	}
	source := "git::file://" + dir
	if inside {
		source += "//" + folder
	}
	if query != "" {
		source += "?" + query
	}
	return source
}

// longName is the length of a cache folder's name above which it is cut. File
// systems allow 255 bytes, and the ref and the call come after it.
const longName = 120

// repositoryName is the name in the cache of a repository found by [classify]:
// that of its whole address. The reference's ends before the first //, which for
// all ssh:// addresses is "ssh:".
func repositoryName(url string) string {
	name := cacheName("git::" + url)
	if len(name) > longName {
		sum := sha256.Sum256([]byte(url))
		name = name[:longName] + "-" + hex.EncodeToString(sum[:8])
	}
	return name
}
