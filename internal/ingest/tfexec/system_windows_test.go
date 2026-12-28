//go:build windows

package tfexec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What only a real Windows can show. The rules that are plain texts are in
// windows_test.go, which runs everywhere.

func TestEngineIsACommandFile(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "terraform.cmd"), "@echo Terraform v1.17.3\r\n")
	env := append(os.Environ(), "PATH="+dir, "GOCASSO_ENGINE=", "TERRAVISION_ENGINE=")
	engine, err := Select("terraform", env)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := CheckVersion(t.Context(), engine, env); err != nil || v.Number != "1.17.3" {
		t.Errorf("version %v, %v", v, err)
	}
}

// The child of an engine, as a provider is one, holds its output file open for as
// long as it runs, and Windows removes no file that is open.
func TestTaskkillEndsTheChildren(t *testing.T) {
	dir := t.TempDir()
	engine, held := filepath.Join(dir, "engine.cmd"), filepath.Join(dir, "held.txt")
	write(t, engine, "@echo off\r\nstart /b ping -n 60 127.0.0.1 > \"%~dp0held.txt\"\r\nping -n 60 127.0.0.1 > nul\r\n")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r := runner{engine: Engine{"terraform", engine}, dir: dir, env: newEnvironment(os.Environ()), grace: time.Second}
	start := time.Now()
	if _, err := r.output(ctx, "plan"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("ended with %v", err)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("took %v", took)
	}
	var err error
	for range 50 {
		if err = os.Remove(held); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("the child still runs, or never did: %v", err)
}

func TestLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	first, err := lockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockFile(path); !errors.Is(err, ErrBusy) {
		t.Errorf("a second lock: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := lockFile(path)
	if err != nil {
		t.Fatalf("after it was given back: %v", err)
	}
	if err := again.Close(); err != nil {
		t.Error(err)
	}
}

// A path in the copy is longer than that of the source, and can be longer than
// the 260 characters of old programs.
func TestOverlayWithLongPaths(t *testing.T) {
	root := filepath.Join(physicalTemp(t), strings.Repeat("a-long-name-of-a-folder"+string(filepath.Separator), 8)+"live")
	write(t, filepath.Join(root, "sub", "main.tf"), "locals {}\r\n")
	o, err := newOverlay(root, filepath.Join(physicalTemp(t), "root"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(o.dir, "sub", "main.tf")); err != nil {
		t.Error(err)
	}
}

func TestOverlayWithAnotherDrive(t *testing.T) {
	module := physicalTemp(t)
	write(t, filepath.Join(module, "net", "net.tf"), "net")
	drive := ""
	for _, letter := range "XYWVUT" {
		if _, err := os.Stat(string(letter) + `:\`); err != nil {
			drive = string(letter) + ":"
			break
		}
	}
	if drive == "" {
		t.Skip("no letter is free")
	}
	if out, err := exec.Command("subst", drive, module).CombinedOutput(); err != nil { //nolint:gosec // this test
		t.Skipf("subst: %v: %s", err, out)
	}
	defer func() {
		if err := exec.Command("subst", drive, "/D").Run(); err != nil {
			t.Error(err)
		}
	}()
	root := filepath.Join(physicalTemp(t), "live")
	write(t, filepath.Join(root, "main.tf"), "root")
	o, err := newOverlay(root, filepath.Join(physicalTemp(t), "root"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.copyDir(drive + `\net`); err != nil {
		t.Fatal(err)
	}
	place := o.inside(drive + `\net`)
	if data, err := os.ReadFile(filepath.Join(place, "net.tf")); err != nil || string(data) != "net" { //nolint:gosec // our file
		t.Errorf("%s: %q, %v", place, data, err)
	}
	if got := string(o.realPaths([]byte(place + `\net.tf`))); got != drive+`\net\net.tf` {
		t.Errorf("the path in a message: %s", got)
	}
}
