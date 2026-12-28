//go:build unix

package tfexec

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// azureEngine is a stand-in that fails to plan for lack of a login, until the
// override names our sign-in. Then it writes down the override and environment.
// With the file hang in its folder that plan does not end.
const azureEngine = `#!/bin/sh
out=$(dirname "$0")
case "$1" in
init) cp "$out/lock" .terraform.lock.hcl ;;
plan)
  if ! grep -q msi_endpoint *_override.tf; then
    echo 'Error: unable to build authorizer for Resource Manager API: could not configure AzureCli Authorizer' >&2
    exit 1
  fi
  cat *_override.tf > "$out/override"; env > "$out/env"
  if [ -e "$out/hang" ]; then exec sleep 600; fi
  while [ $# -gt 0 ]; do [ "$1" = -out ] && echo plan > "$2"; shift; done ;;
show) echo '{}' ;;
graph) echo 'digraph {}' ;;
esac
`

func TestAzureFallback(t *testing.T) {
	lock := func(names ...string) string {
		var b strings.Builder
		for _, n := range names {
			b.WriteString("provider \"registry.terraform.io/hashicorp/" + n + "\" {\n  version = \"4.81.0\"\n}\n")
		}
		return b.String()
	}
	for name, c := range map[string]struct {
		lock         string
		hang, failed bool
		said         string
	}{
		"azurerm":   {lock: lock("azurerm"), said: "Trying again with placeholder credentials"},
		"cancelled": {lock: lock("azurerm"), hang: true, failed: true, said: "Trying again with placeholder credentials"},
		"azuread":   {lock: lock("azurerm", "azuread"), failed: true, said: "The provider azuread signs in to Microsoft Entra ID itself"},
	} {
		t.Run(name, func(t *testing.T) {
			bin, code := t.TempDir(), t.TempDir()
			write(t, filepath.Join(bin, "lock"), c.lock)
			write(t, filepath.Join(code, "main.tf"), "provider \"azurerm\" {\n  features {}\n}\n")
			if c.hang {
				write(t, filepath.Join(bin, "hang"), "")
			}
			engine := filepath.Join(bin, "terraform")
			if err := os.WriteFile(engine, []byte(azureEngine), 0o700); err != nil { //nolint:gosec // it has to be executable
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var said []string
			if c.hang {
				go func() {
					for ctx.Err() == nil {
						if info, err := os.Stat(filepath.Join(bin, "env")); err == nil && info.Size() > 0 {
							cancel()
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()
			}
			r, err := Run(ctx, Options{
				Engine: Engine{"terraform", engine}, Dir: code, TempDir: t.TempDir(),
				Env:    []string{"PATH=/usr/bin:/bin", "ARM_CLIENT_SECRET=real"},
				Notify: func(m string) { said = append(said, m) },
			})
			if (err != nil) != c.failed || c.hang && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if err == nil {
				if !r.MockCreds {
					t.Error("not said to be made with placeholder credentials")
				}
				if err := r.Close(); err != nil {
					t.Error(err)
				}
			}
			if text := strings.Join(said, "\n"); !strings.Contains(text, c.said) {
				t.Errorf("said %q", text)
			}
			override, err := os.ReadFile(filepath.Join(bin, "override")) //nolint:gosec // our own file
			if name == "azuread" {
				if err == nil {
					t.Error("planned again, which cannot help")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			env, err := os.ReadFile(filepath.Join(bin, "env")) //nolint:gosec // our own file
			if err != nil || strings.Contains(string(env), "ARM_CLIENT_SECRET") || !strings.Contains(string(env), "ARM_USE_CLI=false") {
				t.Errorf("%v\n%s", err, env)
			}
			url := regexp.MustCompile(`msi_endpoint = "(http://127\.0\.0\.1:[^"]+)"`).FindSubmatch(override)
			if url == nil {
				t.Fatalf("%s", override)
			}
			if res, err := http.Get(string(url[1])); err == nil { //nolint:noctx // expected to fail
				_ = res.Body.Close()
				t.Error("the sign-in is still there after the run")
			}
		})
	}
}
