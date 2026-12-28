//go:build e2e && unix

package tfexec_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
)

// TestAzurePlan plans Azure code with the real provider, version 5.16.0, and the
// placeholder sign-in, with no way to any other host. The provider takes 430 MB;
// so the test only runs if GOCASSO_AZURE is set.
func TestAzurePlan(t *testing.T) {
	if os.Getenv("GOCASSO_AZURE") == "" {
		t.Skip("set GOCASSO_AZURE to download the azurerm provider and run this")
	}
	source := filepath.Join(tfexectest.Root(t), "testdata", "terraform", "azure")
	o := tfexectest.Options(t, "terraform", source)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	area, err := tfexec.NewArea(o)
	if err != nil {
		t.Fatal(err)
	}
	defer area.Close()
	run := func(args ...string) string {
		t.Helper()
		stdout, stderr, err := area.Run(ctx, tfexec.Command{Program: o.Engine, Dir: area.Dir(), Args: args})
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, stdout, stderr)
		}
		return string(stdout)
	}
	run("init", "-input=false", "-no-color")
	a, err := tfexec.StartAzureSignIn()
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	blocks, err := a.Blocks(area.Dir(), func(m string) { t.Error(m) })
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(area.Dir(), "zz_override.tf"), []byte(blocks), 0o600); err != nil {
		t.Fatal(err)
	}
	out := run("plan", "-input=false", "-refresh=false", "-no-color")
	if !strings.Contains(out, "Plan: 2 to add") {
		t.Error(out)
	}
	t.Log(out[strings.LastIndex(out, "Plan:"):])
}
