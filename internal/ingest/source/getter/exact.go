package getter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// maxAge is how long something that can change is used without asking again.
const maxAge = 24 * time.Hour

// fixedVersion is a version or a tag that looks like one: v1.2.3, = 1.2.3.
var fixedVersion = regexp.MustCompile(`^(?:[=]\s*)?v?\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.+-]+)?$`)

// fixed reports whether a request always means the same content: a commit, or
// one version. A branch, no ref at all and a range of versions do not.
func fixed(kind kind, at location, req Request) bool {
	switch kind {
	case kindRegistry:
		return fixedVersion.MatchString(strings.TrimSpace(req.Version))
	case kindGit:
		return commitHash.MatchString(at.ref) || fixedVersion.MatchString(at.ref)
	case kindArchive:
	}
	return false
}

// exactName is [cacheName] with the version constraint, or with the ref where
// the reference leaves it out.
func exactName(kind kind, at location, req Request) string {
	name, version := cacheName(req.Source), ""
	if url, ok := strings.CutPrefix(req.Source, "git::"); ok && len(name) > longName {
		name = repositoryName(url)
	}
	switch {
	case kind == kindRegistry:
		version = strings.Join(strings.Fields(req.Version), "")
	case at.ref != "" && strings.HasSuffix(name, cacheName("_ref_"+at.ref)):
		// The name has it already.
	default:
		version = at.ref
	}
	if version == "" {
		return name
	}
	// No two versions may share a folder, on file systems that forbid <, > and *
	// or ignore the case neither.
	var b strings.Builder
	for _, r := range version {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r == '.', r == '-', r == ',':
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "%%%x", r)
		}
	}
	return name + "@" + b.String()
}

// placeFile remembers, in a cached module, the folder that the registry gave for
// it and that is not in the source of the call.
const placeFile = ".gocasso-subfolder"

// fetchExact is the cache with the correction of KW-73. If something is due to
// be fetched again and that fails, the old content is used, with a warning.
func (g *Getter) fetchExact(ctx context.Context, kind kind, at location, req Request, dir, subfolder string) (string, error) {
	info, err := os.Stat(dir)
	there := err == nil && info.IsDir()
	if data, err := os.ReadFile(filepath.Join(filepath.Clean(dir), placeFile)); err == nil {
		if subfolder, err = safeSubfolder(string(data), req.Source); err != nil {
			return "", err
		}
	}
	if there && (fixed(kind, at, req) || time.Since(info.ModTime()) < maxAge) {
		g.log("  Skipping download of module %s, found existing folder in module cache", filepath.Base(dir))
		return filepath.Join(dir, subfolder), nil
	}
	found, err := g.fetch(ctx, kind, at, req, dir, subfolder)
	switch {
	case err == nil:
		if place, err := filepath.Rel(dir, found); err == nil && place != filepath.Join(".", subfolder) {
			if err := os.WriteFile(filepath.Join(dir, placeFile), []byte(filepath.ToSlash(place)), 0o600); err != nil {
				return "", err
			}
		}
		now := time.Now()
		return found, os.Chtimes(dir, now, now)
	case !there || ctx.Err() != nil:
		return "", err
	}
	g.warn("could not look for a newer version of module %s, using the one from %s: %v",
		req.Call, info.ModTime().Format("2006-01-02 15:04"), err)
	return filepath.Join(dir, subfolder), nil
}
