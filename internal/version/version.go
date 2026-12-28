// Package version reports which build of gocasso is running.
//
// Release builds inject the values with -ldflags. Builds made with go install
// or go build fall back to what the Go toolchain records in the binary.
//
// Allowed imports from this module: none.
package version

import (
	"runtime"
	"runtime/debug"
	"strings"
)

// Set by the linker in release builds; see .goreleaser.yaml. Never assigned in Go code.
var (
	// Version is the semantic version without a leading "v".
	Version string
	// Commit is the full Git commit hash.
	Commit string
	// Date is the commit date in RFC 3339 form, not the build date, so that
	// builds of one commit are identical.
	Date string
)

const (
	unknown      = "unknown"
	develVersion = "dev"
)

// Info describes a build. No field is ever empty.
type Info struct {
	Version   string
	Commit    string
	Date      string
	GoVersion string
	Platform  string
}

// Get returns the details of the running binary.
func Get() Info {
	bi, _ := debug.ReadBuildInfo()
	return resolve(Info{
		Version:   Version,
		Commit:    Commit,
		Date:      Date,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}, bi)
}

// resolve fills the fields the linker did not set. bi may be nil.
func resolve(info Info, bi *debug.BuildInfo) Info {
	if bi != nil {
		// Taken together or not at all: mixing an injected version with a
		// commit from elsewhere would describe a build that never existed.
		if info.Version == "" && info.Commit == "" && info.Date == "" {
			info = fromBuildInfo(info, bi)
		}
	}
	if info.Version == "" {
		info.Version = develVersion
	}
	if info.Commit == "" {
		info.Commit = unknown
	}
	if info.Date == "" {
		info.Date = unknown
	}
	return info
}

func fromBuildInfo(info Info, bi *debug.BuildInfo) Info {
	if v := bi.Main.Version; v != "(devel)" {
		info.Version = strings.TrimPrefix(v, "v")
	}
	modified := false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			info.Commit = s.Value
		case "vcs.time":
			info.Date = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if modified && info.Commit != "" {
		info.Commit += " (modified)"
	}
	return info
}
