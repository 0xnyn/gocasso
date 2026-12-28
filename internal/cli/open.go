package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// opener shows a file to the user.
type opener interface {
	Open(ctx context.Context, file string) error
}

// systemOpener uses the program that the system has for it.
type systemOpener struct{}

func (systemOpener) Open(ctx context.Context, file string) error {
	args := openCommand(runtime.GOOS, os.Getenv, file)
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput() //nolint:gosec // fixed programs; the file is one argument and no shell reads it
	if err != nil {
		return fmt.Errorf("%s: %w %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// openCommand returns the command that opens a file. The path is absolute, so
// it cannot be taken for an option.
func openCommand(system string, env func(string) string, file string) []string {
	switch {
	case system == "darwin":
		return []string{"open", file}
	case system == "windows":
		// What "start" does, without cmd.exe, to which & in a name is special.
		return []string{"rundll32", "url.dll,FileProtocolHandler", file}
	case env("WSL_DISTRO_NAME") != "":
		// xdg-open finds no browser there; wslview opens the one of Windows.
		return []string{"wslview", file}
	}
	return []string{"xdg-open", file}
}
