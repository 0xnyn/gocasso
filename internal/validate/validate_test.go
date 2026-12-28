package validate

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

const (
	repoRoot = "../.."
	fixture  = "internal/validate/testdata/validator.json.gz"
)

// TestMatchesPython checks every graph file in the repository (the reference's
// gallery and patterns, all expected graphs, and one deliberately broken file
// per rule) and compares the text with what the reference's script prints.
func TestMatchesPython(t *testing.T) {
	t.Parallel()
	checkAll(t, repoRoot)
}

func recorded(t *testing.T, root string) *graph.Dict {
	t.Helper()
	packed, err := fs.ReadFile(os.DirFS(root), fixture)
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict).GetDict("files")
}

func checkAll(t *testing.T, root string) {
	t.Helper()
	counts := map[string]int{}
	for name, want := range recorded(t, root).All() {
		data, err := fs.ReadFile(os.DirFS(repoRoot), name)
		if err != nil {
			t.Fatal(err)
		}
		v, err := graph.DecodeJSON(data)
		want := want.(*graph.Dict)
		if kind, crashed := want.GetStr("raises"); crashed {
			// The script crashes; we must refuse the file with a message.
			if err == nil && check(v, false).OK() {
				t.Errorf("%s: accepted, but the script raises %s", name, kind)
			}
			counts["crash"]++
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		report := check(v, false)
		if text, _ := want.GetStr("output"); report.Text() != text {
			t.Errorf("%s:\n got %s\nwant %s", name, report.Text(), text)
		}
		if want.Get("exit") == graph.Int(0) != report.OK() {
			t.Errorf("%s: OK = %v", name, report.OK())
		}
		switch {
		case !report.OK():
			counts["errors"]++
		case len(report.Warnings) > 0:
			counts["warnings"]++
		default:
			counts["clean"]++
		}
	}
	t.Logf("same output for %d clean files, %d with warnings, %d with errors; %d crash the script",
		counts["clean"], counts["warnings"], counts["errors"], counts["crash"])
	if n := counts["clean"] + counts["warnings"] + counts["errors"]; n < 59+26+41+28 {
		t.Errorf("only %d files compared", n)
	}
}

// Every text the validator can produce must occur in the recorded output, or a
// rule is not covered by the comparison.
func TestFixtureCoversEveryRule(t *testing.T) {
	t.Parallel()
	var all strings.Builder
	for _, v := range recorded(t, repoRoot).All() {
		text, _ := v.(*graph.Dict).GetStr("output")
		all.WriteString(text)
	}
	for _, text := range []string{
		"Top level must be", "Bad node address", "value must be a list", "bad target address", "duplicate targets",
		"Graph mixes aws_*, azurerm_* and google_*", "Graph mixes azurerm_* and google_*",
		"draws a blank icon. Did you mean", "draws a blank icon. Use", "is an old name", "is a container. Point at",
		"is a shared service. List it in aws_group", "is a shared service. List it in azurerm_group",
		"is a shared service.\n", "is drawn as a line between two", "already contains it.", "already contains them.",
		"is drawn in only one of them", "which has numbered copies", "use a lowercase snake_case name", "OK: ",
	} {
		if !strings.Contains(all.String(), text) {
			t.Errorf("no recorded output has %q", text)
		}
	}
}

// This rule is ours: drawing resolves such circles, but hardly as meant.
func TestCircles(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ file, want string }{
		{`{"aws_vpc.a": ["aws_subnet.b"], "aws_subnet.b": ["aws_vpc.a"]}`, "aws_subnet.b and aws_vpc.a list each other"},
		{
			`{"aws_vpc.a": ["aws_subnet.b"], "aws_subnet.b": ["aws_security_group.c"], "aws_security_group.c": ["aws_vpc.a"]}`,
			"aws_security_group.c, aws_subnet.b, aws_vpc.a are containers that are inside each other",
		},
		{`{"aws_vpc.a": ["aws_vpc.a", "aws_subnet.b"], "aws_subnet.b": ["aws_instance.i"]}`, ""},
		{`{"aws_instance.a": ["aws_instance.b"], "aws_instance.b": ["aws_instance.a"]}`, ""},
	} {
		v, err := graph.DecodeJSON([]byte(tt.file))
		if err != nil {
			t.Fatal(err)
		}
		found := slices.DeleteFunc(Graph(v).Warnings, func(w string) bool { return !strings.Contains(w, "each other") })
		if (tt.want == "") != (len(found) == 0) || len(found) > 1 || tt.want != "" && !strings.HasPrefix(found[0], tt.want) {
			t.Errorf("%s: warnings %q", tt.file, found)
		}
		if extra := len(Graph(v).Warnings) - len(check(v, false).Warnings); extra != len(found) {
			t.Errorf("%s: %d warnings that the reference has not", tt.file, extra)
		}
	}
}

// KW-56: an arrow at a shared service is drawn if either end is of a type that
// always has its arrows. The reference's script warns of those from the service.
func TestSharedServiceArrows(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		file         string
		ours, theirs bool // whether there is a warning
	}{
		{`{"aws_kms_key.k": ["aws_lb.l"], "aws_lb.l": []}`, false, true},
		{`{"aws_lb.l": ["aws_kms_key.k"], "aws_kms_key.k": []}`, false, false},
		{`{"aws_kms_key.k": ["aws_instance.i"], "aws_instance.i": []}`, true, true},
		{`{"aws_instance.i": ["aws_kms_key.k"], "aws_kms_key.k": []}`, true, true},
	} {
		v, err := graph.DecodeJSON([]byte(tt.file))
		if err != nil {
			t.Fatal(err)
		}
		warned := func(r Report) bool { return strings.Contains(r.Text(), "is a shared service") }
		if ours, theirs := warned(Graph(v)), warned(check(v, false)); ours != tt.ours || theirs != tt.theirs {
			t.Errorf("%s: warning %t, want %t; the script's %t, want %t", tt.file, ours, tt.ours, theirs, tt.theirs)
		}
	}
}

// What the file says about itself is no part of the graph (KW-47), and the
// loader refuses exactly what has errors here (KW-48).
func TestFormOfTheFile(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ file, err, warning string }{
		{`{"$schema": "s", "aws_vpc.a": []}`, "", ""},
		{`{"$schema": "s", "version": "1", "graph": {"aws_vpc.a": []}}`, "", ""},
		{`{"version": 1, "graph": {"aws_vpc.a": []}}`, "", ""},
		{`{"$schema": 1, "aws_vpc.a": []}`, "must be a text", ""},
		{`{"$schema": "s"}`, "Top level must be", ""},
		{`{"version": "2", "graph": {"aws_vpc.a": []}}`, "has version 2; this program reads version 1", ""},
		{`{"version": "1", "aws_vpc.a": []}`, "not 'aws_vpc.a'", ""},
		{`{"version": "1"}`, "needs the nodes", ""},
		{`{"version": "1", "graph": {"aws_vpc": []}}`, "Bad node address: 'aws_vpc'", ""},
		{`{"aws_vpc.a": ["aws_subnet.b", "aws_subnet.b"]}`, "", "aws_vpc.a lists a target more than once"},
	} {
		v, err := graph.DecodeJSON([]byte(tt.file))
		if err != nil {
			t.Fatal(err)
		}
		errs, warnings := Structure(v)
		r := Graph(v)
		if !slices.Equal(errs, r.Errors) {
			t.Errorf("%s: Structure has %q and Graph %q", tt.file, errs, r.Errors)
		}
		if text := strings.Join(errs, "\n"); (tt.err == "") != (text == "") || !strings.Contains(text, tt.err) {
			t.Errorf("%s: errors %q", tt.file, errs)
		}
		if text := strings.Join(warnings, "\n"); (tt.warning == "") != (text == "") || !strings.Contains(text, tt.warning) {
			t.Errorf("%s: warnings %q", tt.file, warnings)
		}
	}
}

func TestUnhashableTargetsAreReported(t *testing.T) {
	t.Parallel()
	v, err := graph.DecodeJSON([]byte(`{"aws_vpc.a": [["aws_subnet.b"], {"x": 1}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"'aws_vpc.a': bad target address ['aws_subnet.b']",
		"'aws_vpc.a': bad target address {'x': 1}",
	}
	if got := Graph(v).Errors; !slices.Equal(got, want) {
		t.Errorf("errors = %q", got)
	}
}

func TestNodeTypesAreSorted(t *testing.T) {
	t.Parallel()
	types := strings.Fields(nodeTypes)
	if len(types) < 1000 || !slices.IsSorted(types) {
		t.Errorf("%d node types, sorted: %v", len(types), slices.IsSorted(types))
	}
}

// Ratios computed with Python's difflib.
func TestSimilarity(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ab", 120) + "xyz"
	for _, tt := range []struct {
		a, b string
		want float64
	}{
		{"", "", 1},
		{"abc", "", 0},
		{"abcd", "bcde", 0.75},
		{"aws_lambda_function", "aws_lamda_function", 36.0 / 37},
		{"xyz", long, 6.0 / 246}, // a and b are too common to be looked up
		{"abxyz", long, 10.0 / 248},
	} {
		if got := similarity(tt.a, tt.b); got != tt.want {
			t.Errorf("similarity(%.20q, %.20q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
