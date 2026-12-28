package build

import (
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Diagrams are shared, and the path of a folder says who made them and how
// their machine is organised. So the footer has as much of it as tells one
// source from another.

// homes matches the home directory of anybody, on the usual systems.
var homes = regexp.MustCompile(`^(?:[A-Za-z]:)?/(?:(?:Users|home)/[^/]+|root)(?:/|$)`)

// drive matches the start of an absolute path on Windows.
var drive = regexp.MustCompile(`^[A-Za-z]:/`)

// scpLike matches git@host:path.
var scpLike = regexp.MustCompile(`^([^/@:]+(?::[^/@]*)?)@([^/@:]+:.*)$`)

// sourceLabel is the source of a diagram for its reader: a URL without what may
// be a secret, a path from the working directory if it is in there, or else the
// last two parts of the path. It never has a home directory: that is "~".
func sourceLabel(source string) string {
	cwd, _ := os.Getwd()        // unknown: no path is in it
	home, _ := os.UserHomeDir() // unknown: the usual places are known
	return labelOf(source, cwd, home)
}

func labelOf(source, cwd, home string) string {
	forced := "" // go-getter's "git::"
	if i := strings.Index(source, "::"); i > 0 && !strings.ContainsAny(source[:i], "/.") {
		forced, source = source[:i+2], source[i+2:]
	}
	if scheme, _, ok := strings.Cut(source, "://"); ok && !strings.EqualFold(scheme, "file") {
		return forced + publicURL(source)
	} else if ok {
		source = source[len("file://"):]
	} else if m := scpLike.FindStringSubmatch(source); m != nil {
		if m[1] == "git" {
			return forced + source
		}
		return forced + m[2]
	}
	return forced + localPath(slashes(source), slashes(cwd), slashes(home))
}

// publicURL leaves out users, passwords and all parameters but the ones that say
// which version it is.
func publicURL(address string) string {
	u, err := url.Parse(address)
	if err != nil { // print what is certainly harmless
		scheme, rest, _ := strings.Cut(address, "://")
		rest, _, _ = strings.Cut(rest, "?")
		return scheme + "://" + rest[strings.LastIndex(rest, "@")+1:]
	}
	if _, secret := u.User.Password(); secret || u.User.Username() != "git" {
		u.User = nil
	}
	var kept []string
	for part := range strings.SplitSeq(u.RawQuery, "&") {
		if key, _, _ := strings.Cut(part, "="); slices.Contains([]string{"ref", "version", "depth", "archive"}, key) {
			kept = append(kept, part)
		}
	}
	u.RawQuery, u.ForceQuery = strings.Join(kept, "&"), false
	return u.String()
}

func slashes(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// inside returns the way from a folder to what is in it.
func inside(p, folder string) (rest string, ok bool) {
	if folder == "" {
		return "", false
	}
	if p == folder {
		return ".", true
	}
	return strings.CutPrefix(p, strings.TrimSuffix(folder, "/")+"/")
}

func localPath(p, cwd, home string) string {
	if p == "" {
		return ""
	}
	if !path.IsAbs(p) && !drive.MatchString(p) {
		if p == "~" || strings.HasPrefix(p, "~/") {
			return lastTwo(p)
		}
		if clean := path.Clean(p); clean != ".." && !strings.HasPrefix(clean, "../") {
			return p // in the working directory, as the user wrote it
		}
		if cwd == "" {
			return path.Base(p)
		}
		p = path.Join(cwd, p)
	}
	p = path.Clean(p)
	if rest, ok := inside(p, home); ok && home != "/" {
		// The working directory can be around the home directory, such as "/".
		if short, ok := inside(p, cwd); ok && len(cwd) >= len(home) {
			return short
		}
		return lastTwo(path.Join("~", rest))
	}
	if m := homes.FindString(p); m != "" {
		if short, ok := inside(p, cwd); ok && len(cwd) >= len(m) {
			return short
		}
		return lastTwo("~" + p[len(strings.TrimSuffix(m, "/")):])
	}
	if short, ok := inside(p, cwd); ok {
		return short
	}
	return lastTwo(p)
}

func lastTwo(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return strings.Join(parts[max(0, len(parts)-2):], "/")
}
