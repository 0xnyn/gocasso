//go:build e2e && unix

package terragrunt_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/snapshot"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
)

// run plans a folder of units, builds the graph and returns its text. It fails
// if anything in repo changes.
func run(t *testing.T, engine, repo, dir string) string {
	t.Helper()
	before, err := snapshot.Of(repo)
	if err != nil {
		t.Fatal(err)
	}
	found, err := terragrunt.Detect(dir)
	if err != nil || !found.Terragrunt {
		t.Fatal(found, err)
	}
	o := tfexectest.Options(t, engine, dir, tfexectest.Terragrunt(t))
	var notes []string
	o.Notify = func(s string) { notes = append(notes, s) }
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	r, err := terragrunt.Run(ctx, found, o)
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(notes, "\n"))
	}
	st, err := build.New(build.Input{Plan: r.Plan, Graph: r.Graph, CodePath: r.CodePath, Terragrunt: true})
	if err == nil {
		err = build.MakeGraph(st)
	}
	if err != nil {
		t.Fatal(err)
	}
	r.InjectDependencies(st.Graph)
	for _, d := range r.CodePaths {
		if files, err := filepath.Glob(filepath.Join(d, "*.tf")); err != nil || len(files) == 0 {
			t.Errorf("no Terraform files in %s", d)
		}
	}
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if left, err := os.ReadDir(o.TempDir); err != nil || len(left) > 0 {
		t.Errorf("left in the temporary folder: %v %v", left, err)
	}
	if after, err := snapshot.Of(repo); err != nil || after != before {
		t.Errorf("the source changed (%v)", err)
	}
	t.Logf("%d units, mock credentials %v", max(1, len(found.Units)), r.MockCreds)
	return describe(st)
}

func describe(st *enrich.State) string {
	var lines []string
	for node, links := range st.Graph.All() {
		lines = append(lines, node+" -> "+strings.Join(links.Slice(), ", "))
	}
	return strings.Join(lines, "\n")
}

func TestUnits(t *testing.T) {
	repo := filepath.Join(tfexectest.Root(t), "testdata", "terraform", "units")
	const want = `module.compute_app.null_resource.aws_server -> module.compute_app.module.part.null_resource.aws_part, module.network.random_id.aws_subnet
module.compute_app.module.part.null_resource.aws_part[0]~1 -> module.network.random_id.aws_subnet
module.compute_app.module.part.null_resource.aws_part[1]~2 -> module.network.random_id.aws_subnet
module.network.random_id.aws_subnet -> 
module.network.random_pet.aws_vpc -> module.network.random_id.aws_subnet`
	for _, engine := range []string{"terraform", "tofu"} {
		if got := run(t, engine, repo, filepath.Join(repo, "live")); got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", engine, got, want)
		}
	}
	// One unit, with its parent file and its dependency outside of the source.
	got := run(t, "terraform", repo, filepath.Join(repo, "live", "compute", "app"))
	if !strings.HasPrefix(got, "null_resource.aws_server -> ") || strings.Contains(got, "network") {
		t.Error(got)
	}
}

// A source with a double slash and nothing generated: the engine runs in the
// subfolder, and that is where our files must be.
func TestSubfolder(t *testing.T) {
	repo := filepath.Join(tfexectest.Root(t), "testdata", "terraform", "subfolder")
	const want = `null_resource.aws_app -> 
module.shared.null_resource.aws_shared -> null_resource.aws_app`
	if got := run(t, "terraform", repo, filepath.Join(repo, "live", "app")); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The same with a provider that needs credentials: that of an example, with a
// double slash in place of the single one. It is the AWS provider.
func TestPlaceholdersInSubfolder(t *testing.T) {
	repo := t.TempDir()
	if err := os.CopyFS(repo, os.DirFS(filepath.Join(tfexectest.Root(t), "examples", "13-terragrunt"))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(repo, "live", "events", "terragrunt.hcl")
	config, err := os.ReadFile(file) //nolint:gosec // our own copy
	if err != nil {
		t.Fatal(err)
	}
	double := strings.Replace(string(config), "modules/events", "modules//events", 1)
	if double == string(config) && !strings.Contains(double, "modules//events") {
		t.Fatal("the example has another source")
	}
	if err := os.WriteFile(file, []byte(double), 0o600); err != nil { //nolint:gosec // our own copy
		t.Fatal(err)
	}
	if got := run(t, "terraform", repo, filepath.Join(repo, "live", "events")); !strings.Contains(got, "aws_kinesis_stream.events") {
		t.Error(got)
	}
}

// TestReferenceUnits plans the reference's own fixtures, which need the AWS
// provider, with placeholder credentials.
func TestReferenceUnits(t *testing.T) {
	fixtures := filepath.Join(tfexectest.Root(t), "reference", "terravision-0.60", "tests", "fixtures")
	for _, name := range []string{"terragrunt-single", "terragrunt-multi", "terragrunt-remote-state", "terragrunt-includes"} {
		if only := os.Getenv("GOCASSO_REFERENCE_FIXTURES"); only != "" && only != name {
			continue
		}
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(fixtures, name)
			t.Logf("\n%s", run(t, "terraform", dir, dir))
		})
	}
}
