package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Opener shows a file on the user's desktop. With reveal it shows the folder
// that holds the file.
type Opener interface {
	Open(ctx context.Context, file string, reveal bool) error
}

// Desktop opens files with the program that the system has for them.
type Desktop struct {
	// System is a GOOS.
	System string
	// WSL says that this is Linux inside Windows.
	WSL bool
}

// openWait is how long to wait for the opener. It has failed by then if it is
// going to; some stay until the viewer is closed.
const openWait = 5 * time.Second

// Open implements [Opener].
func (d Desktop) Open(ctx context.Context, file string, reveal bool) error {
	args := d.command(file, reveal)
	// Not CommandContext: the viewer outlives the call. Standard output is not
	// connected, so nothing gets into the protocol.
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec,noctx // fixed programs; the file is one argument and no shell reads it
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
		}
		return nil
	case <-time.After(openWait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// command returns the program to run. The path is absolute, so it cannot be
// taken for an option.
func (d Desktop) command(file string, reveal bool) []string {
	if d.System == "darwin" {
		if reveal {
			return []string{"open", "-R", file}
		}
		return []string{"open", file}
	}
	if reveal {
		file = filepath.Dir(file)
	}
	switch {
	case d.System == "windows":
		// What "start" does, without cmd.exe, to which & in a name is special.
		return []string{"rundll32", "url.dll,FileProtocolHandler", file}
	case d.WSL:
		return []string{"wslview", file}
	}
	return []string{"xdg-open", file}
}

type openResult struct {
	Opened string `json:"opened"`
	Reveal bool   `json:"reveal"`
}

func (s *Server) openFile(ctx context.Context, path string, reveal bool) (openResult, error) {
	path, err := s.store.resolve(path)
	if err != nil {
		return openResult{}, err
	}
	if err := s.store.checkOpen(path); err != nil {
		return openResult{}, err
	}
	err = s.cfg.Opener.Open(ctx, path, reveal)
	switch {
	case ctx.Err() != nil:
		return openResult{}, ctx.Err()
	case err != nil:
		s.cfg.Logger.Warn("cannot open a file", "err", err)
		hint := ""
		if strings.HasSuffix(path, ".drawio") && !reveal {
			hint = " No app may be installed for draw.io files: open the file at https://app.diagrams.net (Open Existing Diagram), or install draw.io."
		}
		return openResult{}, errors.New("The file could not be opened here. It is at " + path + "." + hint)
	}
	return openResult{Opened: path, Reveal: reveal}, nil
}
