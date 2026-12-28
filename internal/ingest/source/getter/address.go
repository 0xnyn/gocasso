package getter

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/0xnyn/gocasso/internal/graph"
)

// location is where to get a source from: a URL, a folder in what is there, and
// a branch or tag, "" for the default.
type location struct{ url, subfolder, ref string }

type kind int

const (
	kindArchive kind = iota
	kindGit
	kindRegistry
)

// locate is get_clone_url without the network: for a registry, url is what is
// left to look up.
//
// Upstream quirk (KW-211): a host counts only if it is one of three, and everything else, URLs
// and paths included, is looked up in the public registry.
func locate(source string) (kind, location) {
	switch {
	case isArchive(source):
		return kindArchive, locateArchive(source)
	case strings.HasPrefix(source, "git@git") || strings.Contains(source, "git::"):
		return kindGit, locateGit(source)
	case graph.CheckForDomain(source) && isGitHost(source):
		return kindGit, locateOnGitHost(source)
	default:
		address, rest, _ := strings.Cut(source, "//")
		rest, _, _ = strings.Cut(rest, "//")
		return kindRegistry, location{url: address, subfolder: beforeQuery(rest)}
	}
}

func isGitHost(source string) bool {
	return slices.ContainsFunc([]string{"github.com", "gitlab.com", "bitbucket.org"},
		func(host string) bool { return strings.Contains(source, host) })
}

// isArchive is _is_http_archive.
//
// Upstream quirk (KW-185): only the end of the path counts, so a git URL that ends in
// .zip is an archive as well.
func isArchive(source string) bool {
	base, _ := splitSubfolder(beforeQuery(trimBucketPrefix(source)), "https://", "http://")
	return slices.ContainsFunc([]string{".zip", ".tar.gz", ".tgz", ".tar.bz2", ".tbz2", ".tar.xz", ".txz", ".tar"},
		func(suffix string) bool { return strings.HasSuffix(base, suffix) })
}

func trimBucketPrefix(source string) string {
	return strings.TrimPrefix(strings.TrimPrefix(source, "s3::"), "gcs::")
}

func beforeQuery(s string) string {
	s, _, _ = strings.Cut(s, "?")
	return s
}

// splitSubfolder cuts a URL with one of the protocols at the first // after it.
func splitSubfolder(url string, protocols ...string) (base, rest string) {
	for _, protocol := range protocols {
		if after, ok := strings.CutPrefix(url, protocol); ok {
			repo, rest, _ := strings.Cut(after, "//")
			return protocol + repo, rest
		}
	}
	return url, ""
}

// locateArchive is _handle_http_archive_url.
func locateArchive(source string) location {
	base, rest := splitSubfolder(trimBucketPrefix(source), "https://", "http://")
	return location{url: base, subfolder: beforeQuery(rest)}
}

// afterRef returns what follows the first "?ref=", up to a second one.
//
// Upstream quirk (KW-185): further parameters stay part of the ref, and a ref that is
// not the first parameter is not seen.
func afterRef(s string) string {
	parts := strings.Split(s, "?ref=")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// locateGit is _handle_git_prefix_url.
//
// Differs from upstream: file:// counts as a protocol.
func locateGit(source string) location {
	address := source
	if _, after, ok := strings.Cut(source, "git::"); ok {
		address = after
	}
	if !strings.HasPrefix(address, "ssh://") {
		address = strings.ReplaceAll(address, "git@github.com/", "git@github.com:")
		address = strings.ReplaceAll(address, "git@gitlab.com/", "git@gitlab.com:")
	}
	base, rest := splitSubfolder(address, "https://", "http://", "ssh://", "file://")
	if base == address { // no protocol, or no subfolder
		if !strings.Contains(address, "://") {
			parts := strings.Split(address, "//")
			base = parts[0]
			if len(parts) > 1 {
				rest = parts[1]
			}
		}
		if base == address {
			return location{url: strings.Split(address, "?ref=")[0], ref: afterRef(address)}
		}
	}
	return location{url: base, subfolder: beforeQuery(rest), ref: afterRef(rest)}
}

// locateOnGitHost is _handle_domain_url, for github.com/owner/repo/folder and
// the like, with or without https://.
func locateOnGitHost(source string) location {
	ref := afterRef(source)
	source = strings.Split(source, "?ref=")[0]
	isHTTP := strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://")
	if base, rest, ok := strings.Cut(source, "//"); ok && !isHTTP {
		if strings.Count(source, "//") == 1 {
			base = "https://" + base
		}
		return location{base, beforeQuery(rest), ref}
	}
	if isHTTP && strings.Count(source, "//") > 1 {
		base, rest := splitSubfolder(source, "https://", "http://")
		return location{base, beforeQuery(rest), ref}
	}
	parts := strings.Split(strings.TrimRight(source, "/"), "/")
	repo := 3 // host, owner, repository
	if isHTTP {
		repo = 5
	}
	base, subfolder := source, ""
	if len(parts) > repo {
		base, subfolder = strings.Join(parts[:repo], "/"), strings.Join(parts[repo:], "/")
	}
	if !isHTTP && (subfolder != "" || !strings.Contains(base, "http")) {
		base = "https://" + base
	}
	return location{base, subfolder, ref}
}

// cacheName is the name that clone_files gives a source in the cache.
//
// Upstream quirk (KW-185): a ?ref= after a //subfolder is not part of it, and neither is
// the version of a registry module. Whichever version came first stays.
func cacheName(source string) string {
	var base string
	prefix, rest, found := strings.Cut(source, "::")
	switch {
	case found && (prefix == "s3" || prefix == "gcs"):
		cut, _ := splitSubfolder(rest, "https://", "http://")
		base = prefix + "::" + cut
	case found && prefix == "git":
		cut, _ := splitSubfolder(rest, "https://", "http://", "ssh://", "file://")
		if !strings.Contains(rest, "://") {
			cut, _, _ = strings.Cut(rest, "//")
		}
		base = "git::" + cut
	case strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://"):
		base, _ = splitSubfolder(source, "https://", "http://")
	default:
		base, _, _ = strings.Cut(source, "//")
	}
	base = filepath.ToSlash(base) // a folder of Windows
	return strings.NewReplacer("/", "_", "?", "_", ":", "_", "=", "_").Replace(base)
}

// safeSubfolder is _safe_subfolder: a subfolder must not leave the module.
func safeSubfolder(subfolder, source string) (string, error) {
	if subfolder == "" {
		return "", nil
	}
	cleaned := graph.NormPath(strings.TrimLeft(strings.ReplaceAll(subfolder, `\`, "/"), "/"))
	switch {
	case cleaned == ".":
		return "", nil
	case cleaned == ".." || strings.HasPrefix(cleaned, "../"):
		return "", fmt.Errorf("module source %s names a subfolder outside the module: %s", source, subfolder)
	}
	return cleaned, nil
}

// checkRef is _check_git_ref: a ref must not look like an option to git.
func checkRef(ref, source string) error {
	if strings.HasPrefix(ref, "-") || strings.ContainsFunc(ref, func(r rune) bool { return r < ' ' || unicode.IsSpace(r) }) {
		return fmt.Errorf("module source %s has an invalid ref: %q", source, ref)
	}
	return nil
}
