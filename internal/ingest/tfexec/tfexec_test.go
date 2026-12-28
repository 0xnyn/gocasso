package tfexec

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	snapshotpkg "github.com/0xnyn/gocasso/internal/ingest/tfexec/snapshot"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func program(t *testing.T, path, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	write(t, path, "#!/bin/sh\n"+script)
	if err := os.Chmod(path, 0o700); err != nil { //nolint:gosec // a program
		t.Fatal(err)
	}
}

func TestSelect(t *testing.T) {
	both, only := t.TempDir(), t.TempDir()
	program(t, filepath.Join(both, "terraform"), "")
	program(t, filepath.Join(both, "tofu"), "")
	program(t, filepath.Join(only, "tofu"), "")
	write(t, filepath.Join(only, "terraform"), "not a program")
	for _, c := range []struct {
		choice, path string
		env          []string
		want         string // "" is an error
	}{
		{"", both, nil, "terraform"},
		{"auto", both, nil, "terraform"},
		{"auto", only, nil, "tofu"},
		{"Tofu", both, nil, "tofu"},
		{"terraform", only, nil, ""},
		{"", both, []string{"TERRAVISION_ENGINE=tofu"}, "tofu"},
		{"", both, []string{"TERRAVISION_ENGINE=tofu", "GOCASSO_ENGINE=terraform"}, "terraform"},
		{"terraform", both, []string{"GOCASSO_ENGINE=tofu"}, "terraform"},
		{"pulumi", both, nil, ""},
		{"", "relative:.", nil, ""},
	} {
		e, err := Select(c.choice, append([]string{"PATH=" + c.path}, c.env...))
		if e.Name != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%+v: %v %v", c, e, err)
		}
		var engineError *EngineError
		if err != nil && !errors.As(err, &engineError) {
			t.Errorf("%+v: %T", c, err)
		}
	}
	if _, err := Select("", []string{"PATH="}); !errors.Is(err, ErrEngineNotFound) || !strings.Contains(err.Error(), "'terraform' not found in PATH") {
		t.Error(err)
	}
}

func TestCheckVersion(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "engine")
	for _, c := range []struct{ script, want, problem string }{
		{`echo "Terraform v1.17.3"; echo "on darwin_arm64"`, "Terraform 1.17.3", ""},
		{`[ "$1" = -version ] && echo "OpenTofu v1.13.13"`, "OpenTofu 1.13.13", ""},
		{`echo "Terraform v0.15.5"`, "", "version '0.15.5' is not supported. Please upgrade to >= v1.0.0"},
		{`echo "Terraform v2.0.0-beta1"`, "", "not supported"},
		{`echo hello`, "", "Failed to check terraform version"},
		{`echo broken >&2; exit 3`, "", "broken"},
	} {
		program(t, bin, c.script)
		v, err := CheckVersion(context.Background(), Engine{"terraform", bin}, []string{"PATH=/bin:/usr/bin"})
		if c.problem == "" && (err != nil || v.Product+" "+v.Number != c.want) ||
			c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)) {
			t.Errorf("%s: %v %v", c.script, v, err)
		}
	}
}

func TestEnvironment(t *testing.T) {
	user := []string{
		"TF_VAR_x=1=2", "TF_CLI_ARGS_plan=-parallelism=1", "TF_DATA_DIR=/theirs", "TF_WORKSPACE=w", "TF_LOG=trace",
		"TF_INPUT=true", "AWS_PROFILE=p", "AWS_SECRET_ACCESS_KEY=s", "AWS_DEFAULT_REGION=eu-west-1",
		"GOOGLE_CREDENTIALS=g", "GOOGLE_PROJECT=keep", "EMPTY=",
	}
	got := newEnvironment(user).forEngine("/ours", false).list()
	want := []string{
		"TF_VAR_x=1=2", "TF_CLI_ARGS_plan=-parallelism=1", "TF_INPUT=false", "AWS_PROFILE=p", "AWS_SECRET_ACCESS_KEY=s",
		"AWS_DEFAULT_REGION=eu-west-1", "GOOGLE_CREDENTIALS=g", "GOOGLE_PROJECT=keep", "EMPTY=",
		"TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1", "TF_DATA_DIR=/ours",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	mock := strings.Join(newEnvironment(user).withMockCredentials().list(), " ")
	if strings.Contains(mock, "AWS_PROFILE") || strings.Contains(mock, "SECRET") || strings.Contains(mock, "GOOGLE_CREDENTIALS") ||
		!strings.Contains(mock, "AWS_REGION=eu-west-1") || !strings.Contains(mock, "GOOGLE_PROJECT=keep") {
		t.Error(mock)
	}
	if mock := newEnvironment(nil).withMockCredentials().list(); !slices.Equal(mock, []string{"AWS_REGION=us-east-1"}) {
		t.Error(mock)
	}
}

func TestMissingVariables(t *testing.T) {
	e := &Error{Message: "m", ExitCode: 1, Stderr: "The root module input variable \"vpc_cidr\" is not set, and\n" +
		"input variable \"region\" is not set\ninput variable \"region\" is not set"}
	if got := e.MissingVariables(); !slices.Equal(got, []string{"vpc_cidr", "region"}) {
		t.Error(got)
	}
	for _, part := range []string{
		"Required variable(s) with no value: vpc_cidr, region", "gocasso draw --source <path> --varfile <file.tfvars>",
		`export TF_VAR_vpc_cidr="value"`,
	} {
		if !strings.Contains(e.Error(), part) {
			t.Errorf("no %q in %s", part, e)
		}
	}
	old := &Error{Stderr: "Error: No value for required variable\n\n on a.tf\n 1: variable \"old\" {\n"}
	if got := old.MissingVariables(); !slices.Equal(got, []string{"old"}) {
		t.Error(got)
	}
	if other := (&Error{Message: "m", Stderr: "Reference to undeclared resource"}); other.MissingVariables() != nil {
		t.Error(other)
	}
}

// TestCancelKillsEverything starts a program that ignores the interrupt and has
// a child that does too.
func TestCancelKillsEverything(t *testing.T) {
	dir := t.TempDir()
	bin, pid := filepath.Join(dir, "engine"), filepath.Join(dir, "pid")
	program(t, bin, `trap '' INT
sh -c 'trap "" INT; echo $$ > "$0"; while :; do sleep 0.1; done' "`+pid+`" &
while :; do sleep 0.1; done`)
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	r := runner{engine: Engine{"terraform", bin}, env: newEnvironment([]string{"PATH=/bin:/usr/bin"}), grace: 300 * time.Millisecond}
	start := time.Now()
	_, err := r.output(ctx, "plan")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v", took)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "time limit") {
		t.Error(err)
	}
	data, err := os.ReadFile(pid) //nolint:gosec // our file
	if err != nil {
		t.Fatal(err)
	}
	if alive(t, strings.TrimSpace(string(data))) {
		t.Error("the child still runs")
	}
	if _, err := r.output(ctx, "plan"); !errors.Is(err, context.DeadlineExceeded) {
		t.Error("started after the deadline:", err)
	}
}

func TestStdinIsEmpty(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "engine")
	program(t, bin, `read answer && exit 1; echo "no input"`)
	var stream strings.Builder
	r := runner{engine: Engine{"terraform", bin}, env: newEnvironment(nil), stream: &stream}
	if err := r.text(context.Background()); err != nil || stream.String() != "no input\n" {
		t.Error(err, stream.String())
	}
}

func TestOverrideName(t *testing.T) {
	for _, c := range []struct {
		files []string
		want  string
	}{
		{[]string{"main.tf"}, "zz_gocasso_override.tf"},
		{[]string{"a_override.tf", "override.tf"}, "zz_gocasso_override.tf"},
		{[]string{"zzz_override.tf", "zzzz.tf"}, "zzz~gocasso_override.tf"},
		{[]string{"zzz_override.tf.json"}, "zzz~gocasso_override.tf"},
		{[]string{"zzz_override.tofu"}, "zzz~gocasso_override.tf"},
		{[]string{"zz_gocasso_override.tf"}, "zz_gocasso~gocasso_override.tf"},
	} {
		dir := t.TempDir()
		for _, f := range c.files {
			write(t, filepath.Join(dir, f), "")
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		got := overrideName(entries)
		if got != c.want {
			t.Errorf("%v: %s, want %s", c.files, got, c.want)
		}
		for _, f := range c.files {
			if isOverride(strings.TrimSuffix(f, ".json")) && got <= f {
				t.Errorf("%s does not sort after %s", got, f)
			}
		}
	}
}

func TestOverrideBody(t *testing.T) {
	if got := overrideBody(`/a "b"/${x}`); !strings.Contains(got, `path          = "/a \"b\"/$${x}/gocasso.tfstate"`) {
		t.Error(got)
	}
}

// KW-193: only a block counts, not the word in a comment or a string.
func TestCloudBlock(t *testing.T) {
	for text, want := range map[string]bool{
		"terraform {\n  cloud {\n    organization = \"o\"\n  }\n}\n":                true,
		"terraform {\r\n  cloud {\r\n    organization = \"o\"\r\n  }\r\n}\r\n":      true,
		"# we had cloud { } here once\nterraform {\n  backend \"s3\" {}\n}\n":       false,
		"/*\nterraform {\n  cloud {\n  }\n}\n*/\nlocals {\n  a = 1\n}\n":            false,
		"locals {\n  a = \"our cloud { }\"\n}\n":                                    false,
		"resource \"x_y\" \"z\" {\n  cloud {\n    a = 1\n  }\n}\n":                  false,
		"terraform {\n  cloud {\n    organization = \"o\"\n  }\n}\nlocals { a = \n": true, // unreadable: as before
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "main.tf"), text)
		if got := hasCloudBlock(dir); got != want {
			t.Errorf("%t, want %t, for\n%s", got, want, text)
		}
	}
}

// physicalTemp is t.TempDir without symbolic links.
func physicalTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOverlay(t *testing.T) {
	repo := physicalTemp(t)
	root := filepath.Join(repo, "envs", "prod")
	write(t, filepath.Join(root, "main.tf"), "root")
	write(t, filepath.Join(root, "sub", "x.txt"), "x")
	write(t, filepath.Join(root, "terraform.tfstate"), "state")
	write(t, filepath.Join(root, ".terraform", "terraform.tfstate"), "backend")
	write(t, filepath.Join(repo, "lib", "net", "net.tf"), "net")
	write(t, filepath.Join(repo, "lib", "other.txt"), "other")
	write(t, filepath.Join(repo, "top.txt"), "top")
	for link, target := range map[string]string{"linked.txt": "../../top.txt", "linkdir": "../../lib", "dangling": "nowhere"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshot(t, repo)

	o, err := newOverlay(root, filepath.Join(physicalTemp(t), "root"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(o.realPaths([]byte("in " + o.dir + "/main.tf"))); got != "in "+root+"/main.tf" {
		t.Error(got)
	}
	for path, want := range map[string]string{
		"main.tf": "root", "sub/x.txt": "x", "linked.txt": "top", "linkdir/other.txt": "other",
		"../../top.txt": "top", "../../lib/net/net.tf": "net",
	} {
		if got, err := os.ReadFile(filepath.Join(o.dir, path)); err != nil || string(got) != want { //nolint:gosec // a test
			t.Errorf("%s: %q %v", path, got, err)
		}
	}
	for _, path := range []string{"terraform.tfstate", ".terraform"} {
		if _, err := os.Lstat(filepath.Join(o.dir, path)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s came along", path)
		}
	}
	// Now as after init: a module outside, and one that contains the root.
	data := filepath.Join(filepath.Dir(o.top), "data")
	write(t, filepath.Join(data, "modules", "modules.json"),
		`{"Modules":[{"Key":"","Dir":"."},{"Key":"n","Dir":"`+filepath.ToSlash(repo)+`/lib/net"},{"Key":"r","Dir":"../.."},{"Key":"d","Dir":"`+filepath.ToSlash(data)+`/modules/d"}]}`)
	if err := o.copyLocalModules(data); err != nil {
		t.Fatal(err)
	}
	if manifest, err := os.ReadFile(filepath.Join(data, "modules", "modules.json")); err != nil || //nolint:gosec // ours
		string(manifest) != `{"Modules":[{"Key":"","Dir":"."},{"Key":"n","Dir":"../../lib/net"},{"Key":"r","Dir":"../.."},{"Key":"d","Dir":"`+filepath.ToSlash(data)+`/modules/d"}]}` {
		t.Errorf("%s %v", manifest, err)
	}
	for _, path := range []string{"main.tf", "linked.txt", "sub/x.txt", "../../top.txt", "../../lib/net/net.tf", "../../lib/other.txt"} {
		if err := os.WriteFile(filepath.Join(o.dir, path), []byte("changed"), 0o600); err != nil {
			t.Error(err)
		}
	}
	write(t, filepath.Join(o.dir, "..", "..", "lib", "net", "new.zip"), "new")
	if after := snapshot(t, repo); after != before {
		t.Errorf("the source changed:\n%s\nwas\n%s", after, before)
	}

	var large *TooLargeError
	if _, err := newOverlay(root, filepath.Join(t.TempDir(), "x"), 3); !errors.As(err, &large) || large.Dir != root {
		t.Error(err)
	}
}

func snapshot(t *testing.T, root string) string {
	t.Helper()
	s, err := snapshotpkg.Of(root)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGuard(t *testing.T) {
	root, state := physicalTemp(t), t.TempDir()
	write(t, filepath.Join(root, "main.tf"), "x")
	write(t, filepath.Join(root, lockFileName), "theirs")
	before := snapshot(t, root)
	run := func() *guard {
		g, override, err := acquire(root, state, "/work")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(override); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, lockFileName), "changed by init")
		return g
	}
	g := run()
	if _, _, err := acquire(root, state, "/work"); !errors.Is(err, ErrBusy) {
		t.Error("two runs in one folder:", err)
	}
	if err := g.release(); err != nil {
		t.Error(err)
	}
	if after := snapshot(t, root); after != before {
		t.Errorf("after a run:\n%s\nwas\n%s", after, before)
	}
	// A run that dies: the lock is gone, the changes are not.
	if err := run().lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err := run().release(); err != nil {
		t.Error(err)
	}
	if after := snapshot(t, root); after != before {
		t.Errorf("after a killed run:\n%s\nwas\n%s", after, before)
	}
}

func TestSweep(t *testing.T) {
	temp := t.TempDir()
	dead, fresh, live := filepath.Join(temp, tempPrefix+"dead"), filepath.Join(temp, tempPrefix+"fresh"), filepath.Join(temp, tempPrefix+"live")
	write(t, filepath.Join(dead, aliveName), "")
	write(t, filepath.Join(live, aliveName), "")
	if err := os.Mkdir(fresh, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := lockFile(filepath.Join(live, aliveName))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	sweep(temp)
	for dir, want := range map[string]bool{dead: false, fresh: true, live: true} {
		if _, err := os.Stat(dir); (err == nil) != want {
			t.Errorf("%s: %v", dir, err)
		}
	}
}

func TestMockBlocks(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "main.tf"), "provider \"aws\" {\n  region = \"x\"\n}\nprovider \"aws\" {\n  alias = \"west\"\n  assume_role_with_web_identity {\n    role_arn = \"r\"\n  }\n}\n")
	write(t, filepath.Join(dir, "bad.tf"), "resource {{{")
	write(t, filepath.Join(dir, "a_override.tf"), "provider \"aws\" {\n  alias = \"ignored\"\n}\n")
	write(t, filepath.Join(dir, lockFileName), `provider "registry.terraform.io/hashicorp/google" {`)
	var warnings []string
	got, err := mockBlocks(dir, func(s string) { warnings = append(warnings, s) })
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "bad.tf for provider blocks: ") {
		t.Error(warnings)
	}
	if want := awsBlock("", false) + "\n\n" + awsBlock("west", true) + "\n\n" + googleBlock("google", "") + "\n"; got != want {
		t.Error(got)
	}
	// A role that is null makes the provider warn, or fail.
	if strings.Contains(got, "role_arn") || strings.Count(got, `dynamic "assume_role" {`) != 2 || strings.Count(got, `dynamic "assume_role_with_web_identity" {`) != 1 {
		t.Error(got)
	}
	// Azure has a sign-in of its own, and other providers for it have none.
	blocks, signIn, err := mockProviders(dir, func(string) {})
	if err != nil || signIn != nil || blocks != got {
		t.Error(err, signIn, blocks)
	}
	write(t, filepath.Join(dir, lockFileName), "provider \"registry.terraform.io/hashicorp/azurerm\" {\n  version = \"4.81.0\"\n}\n"+
		"provider \"registry.terraform.io/hashicorp/azuread\" {\n  version = \"3.0.0\"\n}\n")
	blocks, signIn, err = mockProviders(dir, func(string) {})
	if err != nil || signIn == nil {
		t.Fatal(err, signIn)
	}
	if !strings.Contains(blocks, `provider "aws"`) || !strings.Contains(blocks, `msi_endpoint = "`+signIn.url) {
		t.Error(blocks)
	}
	if err := signIn.Close(); err != nil {
		t.Error(err)
	}
	if got := withoutPlaceholders(dir); !slices.Equal(got, []string{"azuread"}) {
		t.Error(got)
	}
}

func TestCredentialErrors(t *testing.T) {
	for output, want := range map[string]bool{
		"Error: No valid credential sources found": true, "api error EXPIREDTOKEN: x": true,
		"The SSO session has expired": true, "google: could not find default credentials.": true,
		"Error: Invalid reference": false, "": false,
		// azurerm 4.81.0, without a login.
		`Error: unable to build authorizer for Resource Manager API: could not configure AzureCli Authorizer: could not parse Azure CLI version`: true,
	} {
		if isCredentialError(output) != want {
			t.Errorf("%q", output)
		}
	}
	got := dataSourcesInError("  with module.a[\"x\"].data.aws_ami.y[0],\n with data.aws_vpc.b,\n with data.aws_vpc.b\n with aws_vpc.c")
	if !slices.Equal(got, []string{"data.aws_vpc.b", `module.a["x"].data.aws_ami.y[0]`}) {
		t.Error(got)
	}
}

func TestOptionsNeedAnEnvironment(t *testing.T) {
	if _, err := Run(context.Background(), Options{Engine: Engine{"terraform", "/bin/true"}, Dir: t.TempDir()}); err == nil {
		t.Error("ran without an environment")
	}
}

// Who may not make links on Windows is told what to do.
func TestLinksForbidden(t *testing.T) {
	t.Parallel()
	cause := errors.New("a required privilege is not held by the client")
	yes, no := func(error) bool { return true }, func(error) bool { return false }
	if err := linkError(cause, yes); !errors.Is(err, cause) || !strings.Contains(err.Error(), "--in-place") {
		t.Errorf("got %v", err)
	}
	if err := linkError(cause, no); err != cause { //nolint:errorlint // the same one
		t.Errorf("another error is changed: %v", err)
	}
	if err := linkError(nil, yes); err != nil {
		t.Errorf("no error becomes %v", err)
	}
}
