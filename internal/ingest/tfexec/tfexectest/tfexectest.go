// Package tfexectest gives tests real engines that cannot reach a cloud
// account. Tests must get engines and environments from here and nowhere else.
//
// The environment is built from nothing: no variable of the developer's shell
// gets in, all credential files are at places that do not exist, HOME is empty
// and instance metadata is off. The engine is a script that starts the real one
// and, for every command but init, sends all HTTP traffic to a closed port. So
// a provider that finds credentials in spite of all this still reaches nobody.
//
// Allowed imports from this module: ingest/tfexec.
package tfexectest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
)

const (
	tofuVersion       = "1.13.13"
	terragruntVersion = "1.2.4"
	searchPath        = "/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin"
)

// deadProxy is an address where nothing listens.
const deadProxy = "http://127.0.0.1:9"

const script = `#!/bin/sh
for v in $(env | cut -d= -f1 | grep -E '^(AWS|GOOGLE|ARM|AZURE|GCP|CLOUDSDK)_'); do
  case "$v" in AWS_REGION|AWS_DEFAULT_REGION) ;; *) unset "$v" ;; esac
done
%s
case "$1" in
  init) unset HTTPS_PROXY HTTP_PROXY https_proxy http_proxy ALL_PROXY ;; # may come from Terragrunt
  version|-version|--version) ;;
  *) export HTTPS_PROXY=%[2]s HTTP_PROXY=%[2]s https_proxy=%[2]s http_proxy=%[2]s ALL_PROXY=%[2]s NO_PROXY= no_proxy= ;;
esac
exec '%[3]s' "$@"
`

// hidden are the settings that keep every cloud SDK from finding credentials.
func hidden() []string {
	return []string{
		"AWS_SHARED_CREDENTIALS_FILE=/nonexistent/aws-credentials", "AWS_CONFIG_FILE=/nonexistent/aws-config",
		"AWS_EC2_METADATA_DISABLED=true", "CLOUDSDK_CONFIG=/nonexistent/gcloud",
		"GOOGLE_APPLICATION_CREDENTIALS=/nonexistent/google.json", "GCE_METADATA_HOST=127.0.0.1:9",
		"AZURE_CONFIG_DIR=/nonexistent/azure", "ARM_USE_CLI=false", "ARM_USE_MSI=false",
	}
}

// Root returns the repository's folder.
func Root(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "..")
}

// Env returns the environment for a test, with extra entries at the end.
// Entries for clouds are refused.
func Env(t testing.TB, extra ...string) []string {
	t.Helper()
	for _, e := range extra {
		for _, prefix := range []string{"AWS_", "GOOGLE_", "ARM_", "AZURE_", "GCP_", "CLOUDSDK_"} {
			if strings.HasPrefix(e, prefix) {
				t.Fatalf("a test must not set %s", e)
			}
		}
	}
	cache := filepath.Join(Root(t), ".tools", "tf-plugin-cache")
	if err := os.MkdirAll(cache, 0o750); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"PATH=" + searchPath, "HOME=" + t.TempDir(), "LANG=C", "TMPDIR=" + os.TempDir(),
		"TF_PLUGIN_CACHE_DIR=" + cache, "TF_PLUGIN_CACHE_MAY_BREAK_DEPENDENCY_LOCK_FILE=1",
	}
	return append(append(env, hidden()...), extra...)
}

// Engine returns a wrapped engine, "terraform" or "tofu". The test is skipped
// if it is not installed.
func Engine(t testing.TB, name string) tfexec.Engine {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(Root(t), ".tools", "tofu-"+tofuVersion, "tofu"))
	if err != nil {
		t.Fatal(err)
	}
	if name == "terraform" {
		if path, err = exec.LookPath(name); err != nil {
			t.Skip("terraform is not installed")
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s is not installed", name)
	}
	return tfexec.Engine{Name: name, Path: Wrap(t, name, path)}
}

// Terragrunt returns the entry for the environment with which Terragrunt is
// found, wrapped like an engine. The test is skipped if it is not installed.
func Terragrunt(t testing.TB) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(Root(t), ".tools", "terragrunt-"+terragruntVersion, "terragrunt"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Skip("terragrunt is not installed")
	}
	return "PATH=" + filepath.Dir(Wrap(t, "terragrunt", path)) + ":" + searchPath
}

// Wrap writes the script for a program and returns its path.
func Wrap(t testing.TB, name, program string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper is a shell script")
	}
	var set strings.Builder
	for _, h := range hidden() {
		set.WriteString("export " + h + "\n")
	}
	file := filepath.Join(t.TempDir(), name)
	//nolint:gosec // a program must be executable
	if err := os.WriteFile(file, fmt.Appendf(nil, script, set.String(), deadProxy, program), 0o700); err != nil {
		t.Fatal(err)
	}
	return file
}

// Options returns options to plan a folder in, with a cache of its own.
func Options(t testing.TB, engine, dir string, extraEnv ...string) tfexec.Options {
	t.Helper()
	return tfexec.Options{
		Engine: Engine(t, engine), Env: Env(t, extraEnv...), Dir: dir, WorkDir: t.TempDir(), CacheDir: t.TempDir(),
		TempDir: t.TempDir(),
	}
}
