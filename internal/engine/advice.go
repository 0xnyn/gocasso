package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/0xnyn/gocasso/internal/ingest/source"
)

// Advice says what to do about an error of [Compile] or [Render], or "" if the
// error says so itself.
func Advice(err error) string {
	var none *source.NoFilesError
	var missing *exec.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Give it more time with --timeout 1h or GOCASSO_TIMEOUT_MINUTES=60; 0 is no limit."
	case errors.As(err, &none):
		return "Name the folder of a root module with --source. A graph file (.tvg.json) or a tfdata.json can be given " +
			"there too, and a plan made elsewhere with --planfile and --graphfile."
	case errors.As(err, &missing) && errors.Is(missing.Err, exec.ErrNotFound) && missing.Name == "git":
		return "Git is needed for this source, or for a module it calls. Install it:\n\n    " + installGit(osFamily(runtime.GOOS, os.Getenv, readOSRelease))
	}
	return ""
}

// installGit has the reference's commands for one family of systems.
func installGit(family string) string {
	switch family {
	case "macos":
		return "brew install git"
	case "debian":
		return "sudo apt update && sudo apt install git"
	case "windows":
		return "winget install --id Git.Git -e"
	}
	return "# https://git-scm.com/download"
}

// osFamily is _get_os_family.
func osFamily(system string, getenv func(string) string, release func() string) string {
	switch system {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	case "linux":
		text := strings.ToLower(release())
		if getenv("WSL_DISTRO_NAME") != "" || strings.Contains(text, "ubuntu") || strings.Contains(text, "debian") {
			return "debian"
		}
	}
	return "other"
}

func readOSRelease() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	return string(data)
}
