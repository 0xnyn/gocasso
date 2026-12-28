//go:build e2e && unix

package tfexec_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/snapshot"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
)

// copyFixture copies testdata/terraform/<name>, so that a mistake cannot harm
// the repository, and returns the copy.
func copyFixture(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "it's a \"copy\"")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(tfexectest.Root(t), "testdata", "terraform", name))); err != nil {
		t.Fatal(err)
	}
	return dir
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func shot(t *testing.T, dir string) string {
	t.Helper()
	s, err := snapshot.Of(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type planDoc struct {
	ResourceChanges []struct {
		Address string
		Change  struct {
			Actions []string
			After   map[string]any
		}
	} `json:"resource_changes"`
}

func (p planDoc) after(address string) map[string]any {
	for _, c := range p.ResourceChanges {
		if c.Address == address {
			return c.Change.After
		}
	}
	return nil
}

func run(t *testing.T, o tfexec.Options) (planDoc, *tfexec.Result) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	r, err := tfexec.Run(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	var doc planDoc
	if err := json.Unmarshal(r.PlanJSON, &doc); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if left, err := os.ReadDir(o.TempDir); err != nil || len(left) > 0 {
		t.Errorf("left in the temporary folder: %v %v", left, err)
	}
	return doc, r
}

// TestSourceUntouched plans fixtures that write files, have remote backends or
// states of their own, and compares the whole repository before and after.
func TestSourceUntouched(t *testing.T) {
	for _, engine := range []string{"terraform", "tofu"} {
		for name, root := range map[string]string{
			"writes": "root", "backend": ".", "cloud": ".", "modules": "envs/prod/app",
		} {
			t.Run(engine+"/"+name, func(t *testing.T) {
				repo := copyFixture(t, name)
				dir := filepath.Join(repo, root)
				write(t, filepath.Join(dir, "terraform.tfstate"), `{"version": 4, "terraform_version": "1.0.0", "serial": 1, "lineage": "x", "outputs": {}, "resources": []}`)
				before := shot(t, repo)
				o := tfexectest.Options(t, engine, dir)
				doc, r := run(t, o)
				if len(doc.ResourceChanges) == 0 {
					t.Error("an empty plan")
				}
				if after := shot(t, repo); after != before {
					t.Errorf("the source changed:\n%s\nwas\n%s", after, before)
				}
				if strings.Contains(string(r.PlanJSON), o.TempDir) {
					t.Error("the plan has a temporary path")
				}
				if name == "writes" {
					keepers, _ := doc.after("random_id.aws_function")["keepers"].(map[string]any)
					if keepers["here"] != dir || keepers["outside"] != "beside the root module\n" {
						t.Errorf("keepers: %v, folder %s", keepers, dir)
					}
				}
			})
		}
	}
}

// TestInPlace checks the fallback: what we and the engine write is undone. What
// a provider writes stays.
func TestInPlace(t *testing.T) {
	for _, name := range []string{"backend", "cloud"} {
		repo := copyFixture(t, name)
		before := shot(t, repo)
		o := tfexectest.Options(t, "terraform", repo)
		o.InPlace = true
		doc, _ := run(t, o)
		if len(doc.ResourceChanges) != 2 {
			t.Errorf("%s: %d changes", name, len(doc.ResourceChanges))
		}
		if after := shot(t, repo); after != before {
			t.Errorf("%s: the source changed:\n%s\nwas\n%s", name, after, before)
		}
	}
}

func TestVariables(t *testing.T) {
	for _, engine := range []string{"terraform", "tofu"} {
		dir := copyFixture(t, "variables")
		o := tfexectest.Options(t, engine, dir)
		_, err := tfexec.Run(context.Background(), o)
		var e *tfexec.Error
		if !errors.As(err, &e) || strings.Join(e.MissingVariables(), " ") != "copies region" && strings.Join(e.MissingVariables(), " ") != "region copies" {
			t.Errorf("%s: %v", engine, err)
		} else if !strings.Contains(e.Error(), "Required variable(s) with no value: ") || strings.Contains(e.Error(), o.TempDir) {
			t.Errorf("%s: %v", engine, err)
		}

		// Relative to the user's folder, not to the module; the last one wins.
		o = tfexectest.Options(t, engine, dir)
		o.WorkDir, o.Dir = filepath.Dir(dir), filepath.Base(dir)
		o.VarFiles = []string{filepath.Join(o.Dir, "first.tfvars"), filepath.Join(o.Dir, "second.tfvars")}
		o.Workspace = "staging"
		doc, _ := run(t, o)
		if len(doc.ResourceChanges) != 4 || doc.after("random_pet.aws_vpc")["prefix"] != "staging-from-second-file" {
			t.Errorf("%s: %+v", engine, doc)
		}

		o = tfexectest.Options(t, engine, dir, "TF_VAR_region=from-environment", "TF_CLI_ARGS_plan=-var=copies=1", "TF_WORKSPACE=other")
		doc, _ = run(t, o)
		if len(doc.ResourceChanges) != 2 || doc.after("random_pet.aws_vpc")["prefix"] != "default-from-environment" {
			t.Errorf("%s: %+v", engine, doc)
		}
	}
}

// slow is a data source that takes long and starts a child.
const slow = `
data "external" "slow" {
  program = ["sh", "-c", "sleep 40; echo '{}'"]
}
`

func running(t *testing.T, pattern string) bool {
	t.Helper()
	return exec.Command("pgrep", "-f", pattern).Run() == nil //nolint:gosec // a test
}

func TestDeadline(t *testing.T) {
	dir := copyFixture(t, "backend")
	write(t, filepath.Join(dir, "slow.tf"), slow)
	o := tfexectest.Options(t, "terraform", dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cancelled time.Time
	o.Notify = func(s string) {
		if strings.HasPrefix(s, "Generating") {
			time.AfterFunc(3*time.Second, func() { cancelled = time.Now(); cancel() })
		}
	}
	_, err := tfexec.Run(ctx, o)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if took := time.Since(cancelled); took > 5*time.Second {
		t.Errorf("took %v to stop", took)
	}
	if running(t, o.TempDir) {
		t.Error("something still runs")
	}
}

// TestKilledRun is not a test but the process that TestSurvivesKill kills.
func TestKilledRun(t *testing.T) {
	dir := os.Getenv("GOCASSO_TEST_KILLED_RUN")
	if dir == "" {
		t.Skip("only for TestSurvivesKill")
	}
	o := tfexectest.Options(t, "terraform", dir)
	o.TempDir, o.CacheDir = os.Getenv("GOCASSO_TEST_TEMP"), os.Getenv("GOCASSO_TEST_CACHE")
	o.InPlace = os.Getenv("GOCASSO_TEST_IN_PLACE") != ""
	o.Notify = func(s string) { _, _ = os.Stdout.WriteString(s + "\n") } //nolint:forbidigo // read by the other process
	_, err := tfexec.Run(context.Background(), o)
	t.Fatal("not killed", err)
}

// TestSurvivesKill kills gocasso with SIGKILL in the middle of a plan.
func TestSurvivesKill(t *testing.T) {
	for _, inPlace := range []string{"", "yes"} {
		fixture, root := "writes", "root"
		if inPlace != "" {
			fixture, root = "backend", "."
		}
		repo := copyFixture(t, fixture)
		dir := filepath.Join(repo, root)
		write(t, filepath.Join(dir, "slow.tf"), slow)
		before := shot(t, repo)
		temp, cache := t.TempDir(), t.TempDir()

		cmd := exec.Command(os.Args[0], "-test.run=^TestKilledRun$", "-test.v") //nolint:gosec // this test
		cmd.Env = append(tfexectest.Env(t), "GOCASSO_TEST_KILLED_RUN="+dir, "GOCASSO_TEST_TEMP="+temp,
			"GOCASSO_TEST_CACHE="+cache, "GOCASSO_TEST_IN_PLACE="+inPlace)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(out)
		planning := false
		for !planning && lines.Scan() {
			planning = strings.HasPrefix(lines.Text(), "Generating")
		}
		if !planning {
			t.Fatal("the plan did not start")
		}
		time.Sleep(4 * time.Second) // by then the archives are written
		if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		during := shot(t, repo)
		if inPlace == "" && during != before {
			t.Errorf("the source changed:\n%s\nwas\n%s", during, before)
		}
		if inPlace != "" && during == before {
			t.Error("in place, but nothing was written; the test shows nothing")
		}
		if left, err := os.ReadDir(temp); err != nil || len(left) != 1 {
			t.Errorf("expected the dead run's folder: %v %v", left, err)
		}
		// The engine outlives us; end it as a reboot would.
		_ = exec.Command("pkill", "-KILL", "-f", temp).Run() //nolint:gosec // a test
		time.Sleep(200 * time.Millisecond)

		// The next run cleans up.
		if err := os.Remove(filepath.Join(dir, "slow.tf")); err != nil {
			t.Fatal(err)
		}
		o := tfexectest.Options(t, "terraform", dir)
		o.TempDir, o.CacheDir, o.InPlace = temp, cache, inPlace != ""
		run(t, o)
		var kept []string
		for line := range strings.Lines(before) {
			if !strings.Contains(line, "slow.tf") {
				kept = append(kept, line)
			}
		}
		if after := shot(t, repo); after != strings.Join(kept, "") {
			t.Errorf("after the next run:\n%s\nwas\n%s", after, before)
		}
	}
}

// TestKeptLock checks that the second run uses the versions of the first.
func TestKeptLock(t *testing.T) {
	dir := copyFixture(t, "cloud")
	o := tfexectest.Options(t, "tofu", dir)
	run(t, o)
	locks, err := filepath.Glob(filepath.Join(o.CacheDir, "locks", "*-tofu.hcl"))
	if err != nil || len(locks) != 1 {
		t.Fatal(locks, err)
	}
	start := time.Now()
	run(t, o)
	t.Logf("second run: %v", time.Since(start))
	// One that no longer fits must not stop the run.
	data, err := os.ReadFile(locks[0])
	if err != nil {
		t.Fatal(err)
	}
	main, err := os.ReadFile(filepath.Join(dir, "main.tf")) //nolint:gosec // a test
	if err != nil {
		t.Fatal(err)
	}
	write(t, locks[0], strings.Replace(string(data), "version ", "version     = \"3.0.0\" #", 1))
	write(t, filepath.Join(dir, "main.tf"), strings.Replace(string(main), `"hashicorp/random" }`, "\"hashicorp/random\"\n version = \">= 3.5.0\" }", 1))
	run(t, o)
}

// Placeholder credentials take the user's roles away, in whatever form they are
// written, and the AWS provider has nothing to say about that.
func TestPlaceholdersForRoles(t *testing.T) {
	for _, engine := range []string{"terraform", "tofu"} {
		t.Run(engine, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "main.tf"), `terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.100"
    }
  }
}
provider "aws" {
  region = "eu-west-1"
}
provider "aws" {
  alias  = "role"
  region = "eu-west-1"
  assume_role {
    role_arn = "arn:aws:iam::123456789012:role/x"
  }
}
provider "aws" {
  alias  = "dynamic"
  region = "eu-west-1"
  dynamic "assume_role" {
    for_each = ["arn:aws:iam::123456789012:role/x"]
    content {
      role_arn = assume_role.value
    }
  }
}
provider "aws" {
  alias  = "web"
  region = "eu-west-1"
  assume_role_with_web_identity {
    role_arn           = "arn:aws:iam::123456789012:role/x"
    web_identity_token = "x"
  }
}
resource "aws_sqs_queue" "plain" {}
resource "aws_sqs_queue" "role" { provider = aws.role }
resource "aws_sqs_queue" "dynamic" { provider = aws.dynamic }
resource "aws_sqs_queue" "web" { provider = aws.web }
`)
			var printed bytes.Buffer
			o := tfexectest.Options(t, engine, dir)
			o.MockCreds, o.Debug = true, &printed
			doc, _ := run(t, o)
			if len(doc.ResourceChanges) != 4 {
				t.Errorf("%d resources", len(doc.ResourceChanges))
			}
			if text := printed.String(); strings.Contains(text, "Missing required argument") || !strings.Contains(text, "Plan: 4 to add") {
				t.Error(text)
			}
		})
	}
}
