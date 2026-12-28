package engine_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/scene"
)

// The defects of project/qa/ACCEPTANCE-2.md, by their numbers.

const testdata = "../../testdata"

// sceneOf draws a state without making files, and returns the warnings.
func sceneOf(t *testing.T, st *enrich.State) (*scene.Scene, []string) {
	t.Helper()
	var warnings []string
	r, err := engine.Render(t.Context(), st, engine.RenderOptions{Warn: func(m string) { warnings = append(warnings, m) }})
	if err != nil {
		t.Fatal(err)
	}
	return r.Scene, warnings
}

// 102: every node of a finished graph is in the picture, unless its type is hidden
// or it is a badge or a line.
func TestNothingIsOmitted(t *testing.T) {
	t.Parallel()
	golden, err := filepath.Glob(testdata + "/golden/*/*/input.tfdata.json")
	if err != nil || len(golden) != 41 {
		t.Fatalf("%d golden cases, %v", len(golden), err)
	}
	files, err := filepath.Glob(testdata + "/graphs/*/*.tvg.json")
	if err != nil || len(files) < 60 {
		t.Fatalf("%d graph files, %v", len(files), err)
	}
	for _, file := range append(golden, files...) {
		st, _ := compile(t, engine.Input{Source: file}, engine.DefaultOptions())
		omitted, err := engine.Omitted(st)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if len(omitted) > 0 {
			t.Errorf("%s: not in the picture: %q", file, omitted)
		}
		// Not only by what the scene says of itself.
		s, _ := sceneOf(t, st)
		drawn := map[string]bool{}
		for _, b := range s.Boxes {
			drawn[b.Name] = true
		}
		for _, e := range s.Edges {
			drawn[e.Name] = true // peerings
		}
		for _, badge := range st.Badges.All() {
			drawn[graph.PyStr(badge)] = true
		}
		provider, err := rules.Lookup(s.Provider)
		if err != nil {
			t.Fatal(err)
		}
		hidden := append(slices.Clone(st.HiddenTypes()), provider.Tables.HideNodes...)
		for node := range st.Graph.All() {
			if !drawn[node] && !slices.Contains(hidden, graph.TypeOf(node)) {
				t.Errorf("%s: %s is not in the scene", file, node)
			}
		}
	}
}

// boxesAround names the boxes around a node, the innermost first.
func boxesAround(s *scene.Scene, node string) string {
	var names []string
	i := slices.IndexFunc(s.Boxes, func(b scene.Box) bool { return b.Name == node })
	if i < 0 {
		return "(not drawn)"
	}
	for i = s.Boxes[i].Parent; i >= 0 && s.Boxes[i].Name != ""; i = s.Boxes[i].Parent {
		names = append(names, s.Boxes[i].Name)
	}
	return strings.Join(names, " < ")
}

// 102, 4: a GKE cluster is a box in its subnet with its node pools in it, and the
// registry is outside.
func TestClusterWithNodePools(t *testing.T) {
	t.Parallel()
	st, _ := compile(t, engine.Input{Source: testdata + "/golden/gcp/gcp-us4-gke/input.tfdata.json"}, engine.DefaultOptions())
	s, warnings := sceneOf(t, st)
	if len(warnings) > 0 {
		t.Errorf("warnings %q", warnings)
	}
	around := "google_container_cluster.primary < google_compute_subnetwork.gke_subnet < tv_gcp_region.us_central1 < google_compute_network.vpc"
	for node, want := range map[string]string{
		"google_container_node_pool.general": around, "google_container_node_pool.highmem": around, "google_container_registry.gcr": "",
	} {
		if got := boxesAround(s, node); got != want {
			t.Errorf("%s is in %q, want %q", node, got, want)
		}
	}
	file := writeFile(t, "gk.tvg.json", `{"google_container_cluster.a":["google_container_node_pool.b"],"google_storage_bucket.z":[]}`)
	report, err := engine.ValidateGraph(file, graph.DefaultLimits())
	if err != nil || !report.OK() || len(report.Warnings) > 0 {
		t.Errorf("%+v, %v", report, err)
	}
	st, _ = compile(t, engine.Input{Source: file}, engine.DefaultOptions())
	s, warnings = sceneOf(t, st)
	if got := boxesAround(s, "google_container_node_pool.b"); got != "google_container_cluster.a" || len(warnings) > 0 {
		t.Errorf("the pool is in %q, warnings %q", got, warnings)
	}
}

// 102: validate says what a drawing would leave out.
func TestValidateSaysWhatIsOmitted(t *testing.T) {
	t.Parallel()
	file := writeFile(t, "a.tvg.json", `{"aws_vpc.a": ["aws_vpc.b", "aws_vpc_peering_connection.p"], "aws_vpc.b": ["aws_subnet.c"],
		"aws_vpc_peering_connection.p": ["aws_vpc.b"], "aws_subnet.c": []}`)
	report, err := engine.ValidateGraph(file, graph.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	st, _ := compile(t, engine.Input{Source: file}, engine.DefaultOptions())
	omitted, err := engine.Omitted(st)
	if err != nil || !slices.Equal(omitted, []string{"aws_vpc_peering_connection.p"}) {
		t.Errorf("omitted %q, %v", omitted, err)
	}
	if !strings.Contains(strings.Join(report.Warnings, "\n"), "aws_vpc_peering_connection.p") {
		t.Errorf("no warning about it: %q", report.Warnings)
	}
}

// chain is a graph file with n boxes inside each other.
func chain(n int) string {
	var b strings.Builder
	b.WriteString("{")
	for i := range n {
		fmt.Fprintf(&b, `"aws_group.g%d":["aws_group.g%d"],`, i, i+1)
	}
	fmt.Fprintf(&b, `"aws_group.g%d":["aws_instance.i"]}`, n)
	return b.String()
}

// allocated returns the bytes that f allocates, and how long it takes.
func allocated(f func()) (uint64, time.Duration) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	f()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc, took
}

// 107: a deeply nested graph is refused, with little work.
func TestDeepGraphIsRefused(t *testing.T) {
	file := writeFile(t, "chain.tvg.json", chain(9000))
	const want = "has 9001 containers inside each other"
	bytes, took := allocated(func() {
		report, err := engine.ValidateGraph(file, graph.DefaultLimits())
		if err != nil || report.OK() || !strings.Contains(report.Errors[0], want) || !strings.Contains(report.Errors[0], "GOCASSO_MAX_DEPTH") {
			t.Errorf("validate: %+v, %v", report, err)
		}
		if _, _, err := engine.Compile(t.Context(), engine.Input{Source: file}, engine.DefaultOptions()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("compile: %v", err)
		}
	})
	if bytes > 100<<20 || took > 5*time.Second {
		t.Errorf("%d MB in %v", bytes>>20, took)
	}
}

// 107: without limits the work grows with the size, not with its square. 3000
// boxes took 315 MB, and 9000 more than 2.6 GB.
func TestValidationIsLinear(t *testing.T) {
	check := func(n int) uint64 {
		v, err := graph.DecodeJSON([]byte(chain(n)))
		if err != nil {
			t.Fatal(err)
		}
		bytes, took := allocated(func() {
			if r := engine.CheckGraph(v, nil, graph.Limits{Bytes: 1}); !r.OK() {
				t.Error(r.Errors)
			}
		})
		if took > 10*time.Second {
			t.Errorf("%d boxes took %v", n, took)
		}
		return bytes
	}
	small, large := check(300), check(1200)
	if large > 6*small {
		t.Errorf("%d MB for 300 boxes, %d MB for four times as many", small>>20, large>>20)
	}
}

// 107: each limit, and how to raise it.
func TestLimitsOfInputs(t *testing.T) {
	t.Parallel()
	small := graph.Limits{Nodes: 4, Edges: 3, Depth: 2, Address: 30, Bytes: 1 << 20}
	for name, c := range map[string]struct{ graph, setting string }{
		"nodes":          {`{"aws_instance.a":[],"aws_instance.b":[],"aws_instance.c":[],"aws_instance.d":[],"aws_instance.e":[]}`, graph.MaxNodesSetting},
		"targets":        {`{"aws_instance.a":["aws_instance.b","aws_instance.c"],"aws_instance.d":["aws_instance.e"]}`, graph.MaxNodesSetting},
		"edges":          {`{"aws_instance.a":["aws_instance.b","aws_instance.c"],"aws_instance.b":["aws_instance.a","aws_instance.c"]}`, graph.MaxEdgesSetting},
		"depth":          {`{"aws_vpc.a":["aws_subnet.b"],"aws_subnet.b":["aws_security_group.c"],"aws_security_group.c":[]}`, graph.MaxDepthSetting},
		"address":        {`{"aws_instance.` + strings.Repeat("a", 40) + `":[]}`, graph.MaxAddressSetting},
		"target address": {`{"aws_instance.a":["aws_instance.` + strings.Repeat("a", 40) + `"]}`, graph.MaxAddressSetting},
		"bytes":          {`{"aws_instance.a":[]` + strings.Repeat(" ", 1<<20) + `}`, graph.MaxInputSetting},
		"within":         {`{"aws_vpc.a":["aws_subnet.b"],"aws_subnet.b":["aws_vpc.a"]}`, ""},
	} {
		file := writeFile(t, "g.tvg.json", c.graph)
		opt := engine.DefaultOptions()
		opt.Limits, opt.Steps.MaxNodes = small, small.Nodes
		_, _, err := engine.Compile(t.Context(), engine.Input{Source: file}, opt)
		report, validateErr := engine.ValidateGraph(file, small)
		said := strings.Join(report.Errors, "\n") + fmt.Sprint(validateErr)
		if c.setting == "" {
			if err != nil || validateErr != nil || !report.OK() {
				t.Errorf("%s: %v, %v, %v", name, err, validateErr, report.Errors)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "set "+c.setting) || !strings.Contains(said, "set "+c.setting) {
			t.Errorf("%s: %v; validate: %s", name, err, said)
		}
	}
	// Plans and dumps, too.
	opt := engine.DefaultOptions()
	opt.Limits.Edges = 1
	for _, in := range []engine.Input{plans("hybrid_network"), {Source: testdata + "/golden/aws/wordpress/input.tfdata.json"}} {
		if _, _, err := engine.Compile(t.Context(), in, opt); err == nil || !strings.Contains(err.Error(), graph.MaxEdgesSetting) {
			t.Errorf("%s: %v", in.Source, err)
		}
	}
	opt = engine.DefaultOptions()
	opt.Limits.Bytes = 100
	if _, _, err := engine.Compile(t.Context(), plans("hybrid_network"), opt); err == nil || !strings.Contains(err.Error(), graph.MaxInputSetting) {
		t.Errorf("a plan that is too large: %v", err)
	}
}

// 107: graphs of any shape within the limits are checked in a short time.
func TestRandomGraphsAreChecked(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	types := []string{"aws_vpc", "aws_subnet", "aws_security_group", "aws_group", "aws_instance", "tv_aws_az"}
	for seed := range 24 {
		if ctx.Err() != nil {
			t.Fatalf("only %d graphs in time", seed)
		}
		r := rand.New(rand.NewPCG(uint64(seed), 7)) //nolint:gosec // a test
		n, edges, near := 50+r.IntN(400), 1+r.IntN(4), 1+r.IntN(60)
		name := func(i int) string { return fmt.Sprintf("%s.n%d", types[(i*7+seed)%len(types)], i) }
		d := &graph.Dict{}
		for i := range n {
			targets := graph.NewList()
			for range r.IntN(edges + 1) {
				to := r.IntN(n) // any circle
				if seed%3 > 0 { // deep or wide, without one
					to = min(n-1, i+1+r.IntN(near))
				}
				targets.Append(graph.Str(name(to)))
			}
			d.Set(name(i), targets)
		}
		start := time.Now()
		report := engine.CheckGraph(d, nil, graph.DefaultLimits())
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("seed %d: %v", seed, took)
		}
		if !report.OK() && !strings.Contains(report.Errors[0], "GOCASSO_MAX_DEPTH") {
			t.Errorf("seed %d: %q", seed, report.Errors)
		}
		if w := strings.Join(report.Warnings, "\n"); strings.Contains(w, "Not in the picture") || strings.Contains(w, "cannot be drawn") {
			t.Errorf("seed %d: %s", seed, w)
		}
	}
}

// 116: a node that a file has twice is an error, or with TerraVision's rules a
// warning.
func TestRepeatedNode(t *testing.T) {
	t.Parallel()
	const twice = `{"aws_vpc.a":["aws_instance.x"],"aws_vpc.a":["aws_instance.y"]}`
	for _, text := range []string{twice, `{"version":"1","graph":` + twice + `}`} {
		file := writeFile(t, "a.tvg.json", text)
		const want = "aws_vpc.a is there more than once"
		report, err := engine.ValidateGraph(file, graph.DefaultLimits())
		if err != nil || report.OK() || !strings.Contains(report.Errors[0], want) {
			t.Errorf("validate: %+v, %v", report, err)
		}
		if _, _, err := engine.Compile(t.Context(), engine.Input{Source: file}, engine.DefaultOptions()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("draw: %v", err)
		}
		_, r := compile(t, engine.Input{Source: file}, compat())
		if text := strings.Join(r.Messages(false), "\n"); !strings.Contains(text, want) {
			t.Errorf("compat: %q", text)
		}
	}
}

// 105: annotation files as Windows PowerShell writes them.
func TestAnnotationsFromPowerShell(t *testing.T) {
	t.Parallel()
	g := writeFile(t, "a.tvg.json", `{"aws_instance.a":["aws_instance.b"]}`)
	const text = "format: 0.3\ntitle: Größe\n"
	for name, content := range map[string]string{"UTF-16": powerShell(text), "with a mark": "\ufeff" + text} {
		file := writeFile(t, "a.yml", content)
		opt := engine.DefaultOptions()
		opt.Annotations = file
		st, _ := compile(t, engine.Input{Source: g}, opt)
		if title := graph.PyStr(st.Annotations.Get("title")); title != "Größe" {
			t.Errorf("%s: %q", name, title)
		}
		if r, err := engine.CheckAnnotations(file, g); err != nil || !r.OK() {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
		// In the folder of the code, and with --annotate for code.
		in := plans("hybrid_network")
		data, err := os.ReadFile(filepath.Join(in.Source, "main.tf"))
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		for name, data := range map[string][]byte{"main.tf": data, "gocasso.yml": []byte(content)} {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, annotate := range []string{"", file} {
			opt.Annotations, in.Source = annotate, dir
			st, _ := compile(t, in, opt)
			if title := graph.PyStr(st.Annotations.Get("title")); title != "Größe" {
				t.Errorf("%s, code: %q", name, title)
			}
		}
	}
}

// 103: a limit below zero is a mistake.
func TestNegativeLimits(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"TIMEOUT_MINUTES", "MAX_NODES", "MAX_EDGES", "MAX_DEPTH", "MAX_ADDRESS", "MAX_INPUT_MB"} {
		for _, prefix := range []string{"GOCASSO_", "TV_"} {
			env := []string{prefix + name + "=-4"}
			if _, _, err := engine.ReadLimits(env); err == nil || !strings.Contains(err.Error(), prefix+name+" must not be negative") {
				t.Errorf("%s: %v", env, err)
			}
			opt := engine.DefaultOptions()
			opt.Ingest.Env = env
			found := engine.Examine(t.Context(), opt)
			if !slices.ContainsFunc(found, func(f engine.Finding) bool {
				return f.Name == prefix+name && f.Status == engine.StatusProblem
			}) {
				t.Errorf("%s: doctor does not mind", env)
			}
		}
	}
}

// 106: warnings of one kind are one line, and the others stand by themselves.
func TestWarningsAreGrouped(t *testing.T) {
	t.Parallel()
	_, r := compile(t, engine.Input{Source: testdata + "/golden/aws/nested-modules/input.tfdata.json"}, engine.DefaultOptions())
	short, all := r.Messages(false), r.Messages(true)
	if len(all) < 30 || len(short) != 2 {
		t.Errorf("%d of %d warnings:\n%s", len(short), len(all), strings.Join(short, "\n"))
	}
	r = engine.Report{Warnings: []enrich.Warning{
		{Message: "live/app: Cannot resolve local.a[b, assigning empty value in module m"},
		{Message: "aws_x.a uses one entry of local.b, and which one cannot be told; it is not linked to any"},
		{Message: "something of its own"},
		{Message: "Cannot resolve local.c, assigning empty value in module n"},
	}}
	want := []string{
		"something of its own",
		"2 expressions in calls of modules could not be worked out from the code, such as live/app: local.a[b in module m. " +
			"A link or label that depends on one may be missing; --debug lists them all.",
		"aws_x.a uses one entry of local.b, and which one cannot be told; it is not linked to any",
	}
	if got := r.Messages(false); !slices.Equal(got, want) {
		t.Errorf("got %s", strings.Join(got, "\n"))
	}
}

// fakeEngine puts a program into a folder that says who it is and then fails.
func fakeEngine(t *testing.T, dir, name, product string) {
	t.Helper()
	script := "#!/bin/sh\ncase \"$1\" in -version) echo \"" + product + " v1.9.0\";; *) echo \"" + product + " was asked to plan\" >&2; exit 1;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil { //nolint:gosec // a program
		t.Fatal(err)
	}
}

// 109: a folder with .tofu files is planned with OpenTofu.
func TestTofuFilesChooseTheEngine(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the engines are shell scripts")
	}
	both, only := t.TempDir(), t.TempDir()
	fakeEngine(t, both, "terraform", "Terraform")
	fakeEngine(t, both, "tofu", "OpenTofu")
	fakeEngine(t, only, "terraform", "Terraform")
	for name, c := range map[string]struct {
		files              []string
		path, engine, want string
	}{
		"only .tofu":            {[]string{"main.tofu"}, both, "", "OpenTofu was asked"},
		"auto":                  {[]string{"main.tofu"}, both, "auto", "OpenTofu was asked"},
		".tofu.json":            {[]string{"main.tofu.json"}, both, "", "OpenTofu was asked"},
		"both kinds":            {[]string{"main.tofu", "a.tf"}, both, "", "OpenTofu was asked"},
		"only .tf":              {[]string{"main.tf"}, both, "", "Terraform was asked"},
		"no OpenTofu":           {[]string{"main.tofu"}, only, "", "Terraform cannot read"},
		"Terraform, only .tofu": {[]string{"main.tofu"}, both, "terraform", "use --engine tofu"},
		"Terraform, both kinds": {[]string{"main.tofu", "a.tf"}, both, "terraform", "Terraform was asked"},
	} {
		dir := t.TempDir()
		for _, f := range c.files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		opt := engine.DefaultOptions()
		opt.Ingest.Env, opt.Ingest.Engine = []string{"PATH=" + c.path + ":/usr/bin:/bin"}, c.engine
		_, _, err := engine.Compile(t.Context(), engine.Input{Source: dir}, opt)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	opt := engine.DefaultOptions()
	opt.Ingest.Env = []string{"PATH=" + both}
	if !slices.ContainsFunc(engine.Examine(t.Context(), opt), func(f engine.Finding) bool {
		return f.Name == "used" && strings.Contains(f.Text, "for a folder with .tofu files")
	}) {
		t.Error("doctor does not explain it")
	}
}

// 101, 20: --source with a repository in a folder, on any host, and what is none.
func TestSourcesOfAllKinds(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs git and a shell")
	}
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_SSH_COMMAND", "false")
	root, programs := t.TempDir(), t.TempDir()
	fakeEngine(t, programs, "terraform", "Terraform")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // a test's own arguments
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	work, bare := filepath.Join(root, "work"), filepath.Join(root, "infra.git")
	git("init", "--quiet", work)
	if err := os.MkdirAll(filepath.Join(work, "app"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "app", "main.tf"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	git("-C", work, "add", ".")
	git("-C", work, "commit", "--quiet", "-m", "one")
	git("clone", "--quiet", "--bare", work, bare)
	for source, want := range map[string]string{
		"file://" + bare + "//app":        "Terraform was asked",
		"git::file://" + bare + "//app":   "Terraform was asked",
		bare + "//app":                    "Terraform was asked",
		"infra.git//app":                  "Terraform was asked",
		filepath.Join(work, "app"):        "Terraform was asked",
		"git@git.example.invalid:x/y.git": "git clone",
		"ftp://git.example.invalid/x":     "not a protocol of Git",
		"git.example.invalid/x/y":         "without a protocol",
		"infra/prod/eu":                   "Source directory not found",
	} {
		opt := engine.DefaultOptions()
		opt.Steps.WorkDir = root
		opt.Ingest.Env, opt.Ingest.CacheDir = []string{"PATH=" + programs + ":" + os.Getenv("PATH")}, t.TempDir()
		_, report, err := engine.Compile(t.Context(), engine.Input{Source: source}, opt)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(fmt.Sprint(err, report.Warnings), "registry.terraform.io") {
			t.Errorf("%s: %v, want %q", source, err, want)
		}
	}
}

// 110: a value that is hidden for the name of its attribute is hidden wherever it
// is copied to, in each output.
func TestCopiesOfUnmarkedSecrets(t *testing.T) {
	t.Parallel()
	const secret = "Tr0ub4dor-and-3" //nolint:gosec // G101: made up
	inBase64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	if _, err := z.Write([]byte("connect with " + secret)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	plants := map[string]graph.Value{
		"password": graph.Str(secret), "description": graph.Str("uses " + secret + " for now"),
		"tags": func() graph.Value {
			d := &graph.Dict{}
			d.Set("Note", graph.Str("ask for "+secret))
			d.Set("Auth", graph.Str(inBase64("admin:"+secret)))
			d.Set("Blob", graph.Str(inBase64(zipped.String())))
			d.Set("Region", graph.Str("eu-west-1"))
			return d
		}(),
	}
	data, err := os.ReadFile(testdata + "/golden/aws/static-website/input.tfdata.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	dump := v.(*graph.Dict)
	plant := func(d *graph.Dict) {
		for key, x := range plants {
			d.Set(key, x)
		}
	}
	for _, part := range []string{"meta_data", "original_metadata"} {
		for node := range dump.GetDict(part).All() {
			plant(dump.GetDict(part).GetDict(node))
		}
	}
	for _, list := range []*graph.List{dump.GetList("tf_resources_created"), dump.GetDict("plandata").GetList("resource_changes")} {
		for _, x := range list.Items {
			if after := x.(*graph.Dict).GetDict("change").GetDict("after"); after != nil {
				plant(after)
			}
		}
	}
	comments := &graph.Dict{}
	comments.Set("aws_s3_bucket.x", graph.Str("the login is "+secret))
	dump.Set("tf_comments", comments)
	file := writeFile(t, "tfdata.json", string(graph.EncodeJSON(dump, graph.JSONFormat{})))

	opt := engine.DefaultOptions()
	opt.AI = engine.AIOptions{Backend: "ollama", Preview: true}
	st, report := compile(t, engine.Input{Source: file}, opt)
	page, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"html"}})
	if err != nil {
		t.Fatal(err)
	}
	before, err := enrich.FromReplay(dump)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"html": string(page.Files["html"]), "prompt": report.AIPreview, "tfdata.json": string(build.EncodeDump(before, overlay.NewDumpRedactor(before))),
	} {
		for form, hidden := range map[string]string{"clear": secret, "base64": inBase64("admin:" + secret)[:16], "gzip": inBase64(zipped.String())[:40]} {
			if strings.Contains(text, hidden) {
				t.Errorf("%s has the secret in %s", name, form)
			}
		}
		if !strings.Contains(text, "(sensitive)") || !strings.Contains(text, "eu-west-1") {
			t.Errorf("%s: nothing is hidden, or too much", name)
		}
	}
}

// 112: by unit, a resource that has a copy in each subnet of another unit is drawn
// once.
func TestUnitsHaveEachResourceOnce(t *testing.T) {
	t.Parallel()
	const example = "../../examples/16-multi-unit-stack"
	in := engine.Input{Source: example + "/live", StackPlans: example + "/plans"}
	count := func(groupBy string) map[string]int {
		opt := engine.DefaultOptions()
		opt.GroupBy = groupBy
		st, report := compile(t, in, opt)
		r, err := engine.Render(t.Context(), st, engine.RenderOptions{Units: report.Units})
		if err != nil {
			t.Fatal(err)
		}
		n := map[string]int{}
		for _, b := range r.Scene.Boxes {
			n[strings.Split(b.Name, "~")[0]]++
		}
		if groupBy != "" {
			for _, e := range r.Scene.Edges {
				if strings.Contains(r.Scene.Boxes[e.From].Name+r.Scene.Boxes[e.To].Name, "~2") {
					t.Errorf("an arrow at a copy: %s to %s", r.Scene.Boxes[e.From].Name, r.Scene.Boxes[e.To].Name)
				}
			}
		}
		return n
	}
	networks, units := count(""), count(engine.GroupByUnit)
	for _, resource := range []string{"aws_alb.api", "aws_rds_postgres.orders"} {
		if networks[resource] != 2 || units[resource] != 1 {
			t.Errorf("%s is drawn %d times, by unit %d times", resource, networks[resource], units[resource])
		}
	}
}

// Tokens in tags, plain and in more layers of encoding than are looked through,
// are in none of the outputs. They ended the program with a stack overflow.
func TestTokensInTags(t *testing.T) {
	t.Parallel()
	const fake = "FAKEfake0123456789FAKEfake0123456789"
	secrets := map[string]string{
		"github": "ghp_" + fake, "gitlab": "glpat-" + fake, "slack": "xoxb-" + fake, "jwt": "eyJ" + fake + ".eyJ" + fake + "." + fake,
	}
	tags := &graph.Dict{}
	tags.Set("Region", graph.Str("eu-west-1"))
	var hidden []string
	for kind, token := range secrets {
		for layers := range 13 {
			hidden = append(hidden, token)
			tags.Set(fmt.Sprintf("%s-%d", kind, layers), graph.Str(token))
			if layers%3 == 2 {
				token = string(graph.EncodeJSON(graph.NewList(graph.Str(token)), graph.JSONFormat{}))
			}
			token = base64.RawURLEncoding.EncodeToString([]byte(token))
		}
	}
	for name, text := range outputsWith(t, func(attrs *graph.Dict) { attrs.Set("tags", tags) }) {
		for _, form := range hidden {
			if strings.Contains(text, form) {
				t.Errorf("%s has %.80s", name, form)
			}
		}
		if !strings.Contains(text, "(sensitive)") || !strings.Contains(text, "eu-west-1") {
			t.Errorf("%s: nothing is hidden, or too much", name)
		}
	}
}

// outputsWith draws a golden case with other attributes on each resource, and
// returns what must have no secrets: the page, the prompt and the debug dump.
func outputsWith(t *testing.T, plant func(attrs *graph.Dict)) map[string]string {
	t.Helper()
	data, err := os.ReadFile(testdata + "/golden/aws/static-website/input.tfdata.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	dump := v.(*graph.Dict)
	for _, part := range []string{"meta_data", "original_metadata"} {
		for node := range dump.GetDict(part).All() {
			plant(dump.GetDict(part).GetDict(node))
		}
	}
	for _, list := range []*graph.List{dump.GetList("tf_resources_created"), dump.GetDict("plandata").GetList("resource_changes")} {
		for _, x := range list.Items {
			if after := x.(*graph.Dict).GetDict("change").GetDict("after"); after != nil {
				plant(after)
			}
		}
	}
	file := writeFile(t, "tfdata.json", string(graph.EncodeJSON(dump, graph.JSONFormat{})))
	opt := engine.DefaultOptions()
	opt.AI = engine.AIOptions{Backend: "ollama", Preview: true}
	st, report := compile(t, engine.Input{Source: file}, opt)
	page, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"html"}})
	if err != nil {
		t.Fatal(err)
	}
	before, err := enrich.FromReplay(dump)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"html": string(page.Files["html"]), "prompt": report.AIPreview, "tfdata.json": string(build.EncodeDump(before, overlay.NewDumpRedactor(before))),
	}
}

// Secrets that are keys: of tags, of maps in maps, and of maps in lists. One is
// known for the attribute with its copy, one for its form, one is encoded.
func TestSecretsAsKeys(t *testing.T) {
	t.Parallel()
	const known, token = "Tr0ub4dor-and-3", "ghp_FAKEfake0123456789FAKEfake0123456789" //nolint:gosec // G101: made up
	encoded := base64.StdEncoding.EncodeToString([]byte("admin:" + known))
	plant := func(attrs *graph.Dict) {
		secrets := func(x graph.Value) *graph.Dict {
			d := &graph.Dict{}
			for _, key := range []string{known, token, encoded, "password", "Region"} {
				d.Set(key, x)
			}
			return d
		}
		attrs.Set("password", graph.Str(known))
		attrs.Set("tags", secrets(graph.Str("eu-west-1")))
		attrs.Set("nested", secrets(secrets(graph.Str("inner"))))
		attrs.Set("rules", graph.NewList(secrets(graph.Int(1)), secrets(graph.NewList(secrets(graph.Int(2))))))
	}
	for name, text := range outputsWith(t, plant) {
		for _, s := range []string{known, token, encoded} {
			if strings.Contains(text, s) {
				t.Errorf("%s has %s", name, s)
			}
		}
		for _, s := range []string{"(sensitive)", "(sensitive 2)", "(sensitive 3)", "Region", "password", "eu-west-1"} {
			if !strings.Contains(text, s) {
				t.Errorf("%s lacks %s", name, s)
			}
		}
	}
}

// Settings with secret names in JSON whose quotes are escaped, and base64 whose
// slashes are, in words around. Each value is there once, so none is found for its
// copy elsewhere.
func TestQuotedSecrets(t *testing.T) {
	t.Parallel()
	inBase64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	zipped := func(s string) string {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		if _, err := z.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return inBase64(b.String())
	}
	var hidden []string
	planted := func() string {
		s := fmt.Sprintf("Tr0ub4dor-%d-x", 100+len(hidden))
		hidden = append(hidden, s)
		return s
	}
	texts := &graph.Dict{}
	for levels := 1; levels <= 3; levels++ {
		for i, form := range []string{
			`{"password": "%s", "user": "shop"}`, `[{"name":"DB_PASSWORD","value":"%s"}]`, `"password": "%s" and`, `password = "%s"`,
			`DB_PASSWORD=%s`, `password: %s`, `mysql --password "%s" -h db`, `mysql --password %s -h db`,
		} {
			s := fmt.Sprintf(form, planted())
			for range levels {
				s = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
			}
			texts.Set(fmt.Sprintf("text-%d-%d", levels, i), graph.Str("surely "+s+" kept"))
		}
	}
	for i := range 40 { // some have slashes, wherever they are
		s := "DB_PASSWORD=" + planted() + " ??>?~~\u00ff\u00fe" + strings.Repeat("?", i)
		for how, code := range map[string]string{"plain": inBase64(s), "gzip": zipped(s)} {
			if strings.Contains(code, "/") {
				hidden = append(hidden, strings.ReplaceAll(code, "/", `\/`), code)
				texts.Set(fmt.Sprintf("%s-%d", how, i), graph.Str(`surely {"data": "\n`+strings.ReplaceAll(code, "/", `\/`)+`"} kept`))
			}
		}
	}
	containers := &graph.Dict{}
	containers.Set("command", graph.NewList(graph.Str("sh"), graph.Str("-c"), graph.Str(`curl -d "{\"api_key\": \"`+planted()+`\"}" shop`)))
	texts.Set("containers", graph.Str(graph.EncodeJSON(graph.NewList(containers), graph.JSONFormat{})))
	plant := func(attrs *graph.Dict) {
		attrs.Set("tags", texts)
		attrs.Set("container_definitions", texts.Get("containers"))
		attrs.Set("description", texts.Get("text-2-0"))
	}
	for name, text := range outputsWith(t, plant) {
		for _, s := range hidden {
			quoted := strings.ReplaceAll(s, `\`, `\\`) // in the JSON of the outputs
			if strings.Contains(text, s) || strings.Contains(text, quoted) {
				t.Errorf("%s has %s", name, s)
			}
		}
		for _, s := range []string{"surely", "kept", "(sensitive)", "shop", "-h db"} {
			if !strings.Contains(text, s) {
				t.Errorf("%s lacks %s", name, s)
			}
		}
	}
}
