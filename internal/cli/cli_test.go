package cli

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/rogpeppe/go-internal/testscript"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/0xnyn/gocasso/internal/icons"
)

// TestMain lets scripts run "gocasso" as a real subprocess of the test binary.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"gocasso": func() {
			os.Exit(Main(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
		},
		// Engines that replay a plan; see fakeEngine.
		"terraform": func() { fakeEngine("Terraform v1.17.3") },
		"tofu":      func() { fakeEngine("OpenTofu v1.13.13") },
		// The redirection of Windows PowerShell 5: UTF-16 with a byte order mark.
		"toutf16": func() {
			data, err := os.ReadFile(os.Args[1]) //nolint:gosec // named by the script
			if err != nil {
				panic(err)
			}
			out := []byte{0xff, 0xfe}
			for _, u := range utf16.Encode([]rune(string(data))) {
				out = binary.LittleEndian.AppendUint16(out, u)
			}
			if err := os.WriteFile(os.Args[2], out, 0o600); err != nil { //nolint:gosec // named by the script
				panic(err)
			}
		},
		// "retitle FILE OLD NEW" edits a label, as draw.io does.
		"retitle": func() {
			data, err := os.ReadFile(os.Args[1]) //nolint:gosec // named by the script
			if err != nil {
				panic(err)
			}
			text := strings.Replace(string(data), `value="`+os.Args[2]+`"`, `value="`+os.Args[3]+`"`, 1)
			if text == string(data) {
				panic("no label " + os.Args[2])
			}
			if err := os.WriteFile(os.Args[1], []byte(text), 0o600); err != nil { //nolint:gosec // named by the script
				panic(err)
			}
		},
		// What --show starts, on macOS and elsewhere.
		"open":     recordOpened,
		"xdg-open": recordOpened,
		// A scanner that prints a recorded report and fails, as Checkov does.
		"checkov": func() {
			data, err := os.ReadFile(os.Getenv("REPO") + "/testdata/overlay/scan-checkov-wordpress.json") //nolint:gosec // set by TestScripts
			if err != nil {
				panic(err)
			}
			if _, err := os.Stdout.Write(data); err != nil {
				panic(err)
			}
			os.Exit(1)
		},
	})
}

// fakeEngine does as much of an engine's work as gocasso needs, without
// providers: the plan and its graph are files in the folder FAKE. It appends its
// arguments to the file $LOG.
func fakeEngine(version string) {
	check := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	printFile := func(name string) {
		data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE"), name)) //nolint:gosec // set by the script
		check(err)
		_, err = os.Stdout.Write(data)
		check(err)
	}
	args := os.Args[1:]
	if args[0] == "-version" {
		if v := os.Getenv("FAKE_VERSION"); v != "" {
			version = v
		}
		_, err := os.Stdout.WriteString(version + "\n")
		check(err)
		return
	}
	log, err := os.OpenFile(os.Getenv("LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // set by the script
	check(err)
	_, err = log.WriteString(filepath.Base(os.Args[0]) + " " + strings.Join(args, " ") + "\n")
	check(errors.Join(err, log.Close()))
	switch args[0] {
	case "plan":
		if text := os.Getenv("FAKE_ERROR"); text != "" {
			_, err := os.Stderr.WriteString(text + "\n")
			check(err)
			os.Exit(1)
		}
		_, err := os.Stdout.WriteString("the engine's own words\n")
		check(err)
		check(os.WriteFile(args[len(args)-1], nil, 0o600)) //nolint:gosec // our own temporary file
	case "show":
		printFile("plan.json")
	case "graph":
		printFile("graph.dot")
	}
}

func recordOpened() {
	if err := os.WriteFile("opened.txt", []byte(strings.Join(os.Args[1:], " ")+"\n"), 0o600); err != nil { //nolint:gosec // a fixed name
		panic(err)
	}
}

// denseGraph links each of n servers to each of n queues, which takes long to lay
// out.
func denseGraph(n int) string {
	var queues, servers []string
	for i := range n {
		queues = append(queues, fmt.Sprintf(`"aws_sqs_queue.q%d"`, i))
	}
	for i := range n {
		servers = append(servers, fmt.Sprintf(`"aws_instance.s%d": [%s]`, i, strings.Join(queues, ", ")))
	}
	return "{" + strings.Join(servers, ",\n") + "}"
}

// TestScripts runs the scenarios in testdata/script. Set UPDATE_SCRIPTS=1 to
// rewrite expected output, and review the diff as a behaviour change.
func TestScripts(t *testing.T) {
	t.Parallel()
	testscript.Run(t, testscript.Params{
		Dir: "testdata/script",
		Setup: func(e *testscript.Env) error {
			// Only the programs above: a script must never start a real engine, which
			// would find the credentials of whoever runs the tests.
			bin := filepath.SplitList(e.Getenv("PATH"))[0]
			e.Setenv("PATH", bin)
			e.Setenv("BIN", bin)
			for _, name := range []string{"HOME", "USERPROFILE", "LocalAppData"} {
				e.Setenv(name, filepath.Join(e.WorkDir, "home"))
			}
			e.Setenv("LOG", filepath.Join(e.WorkDir, "engine.log"))
			if err := os.WriteFile(filepath.Join(e.WorkDir, "dense.tvg.json"), []byte(denseGraph(40)), 0o600); err != nil {
				return err
			}
			root, err := filepath.Abs("../..")
			e.Setenv("REPO", filepath.ToSlash(root))
			return err
		},
		// [icons] is true unless the binary was built with the noicons tag.
		Condition: func(cond string) (bool, error) {
			if cond == "icons" {
				return icons.HasEmbedded(), nil
			}
			return false, fmt.Errorf("unknown condition %q", cond)
		},
		RequireExplicitExec: true,
		RequireUniqueNames:  true,
		UpdateScripts:       os.Getenv("UPDATE_SCRIPTS") != "",
	})
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

// The scripts can only tell success from failure, so exact codes are checked here.
func TestExitCodes(t *testing.T) {
	t.Parallel()

	const files = "../validate/testdata/broken/"
	tests := map[string]struct {
		args   []string
		stdout io.Writer
		want   int
	}{
		"success":            {[]string{"version"}, io.Discard, 0},
		"no arguments":       {nil, io.Discard, 0},
		"output fails":       {[]string{"version"}, brokenWriter{}, 1},
		"unknown command":    {[]string{"nonsense"}, io.Discard, 2},
		"unknown flag":       {[]string{"version", "--nonsense"}, io.Discard, 2},
		"draw no code":       {[]string{"draw"}, io.Discard, 1}, // this folder has none
		"draw bad format":    {[]string{"draw", "--source", "x.json", "--format", "webp"}, io.Discard, 2},
		"draw bad layout":    {[]string{"draw", "--source", "x.json", "--layout", "neato"}, io.Discard, 2},
		"draw bad engine":    {[]string{"draw", "--engine", "pulumi"}, io.Discard, 2},
		"draw bad backend":   {[]string{"draw", "--ai-annotate", "x"}, io.Discard, 2},
		"draw a file":        {[]string{"draw", "--source", "main.tf"}, io.Discard, 1},
		"draw no folder":     {[]string{"draw", "--source", "/no/such/folder"}, io.Discard, 1},
		"draw unreadable":    {[]string{"draw", "--source", "missing.json"}, io.Discard, 1},
		"draw plan alone":    {[]string{"draw", "--planfile", "p.json"}, io.Discard, 2},
		"draw graph alone":   {[]string{"draw", "--graphfile", "g.dot"}, io.Discard, 2},
		"draw no plan":       {[]string{"draw", "--planfile", "p.json", "--graphfile", "g.dot", "--source", ".."}, io.Discard, 1},
		"html bad scanner":   {[]string{"html", "--source", "x.json", "--security", "x"}, io.Discard, 2},
		"html unreadable":    {[]string{"html", "--source", "missing.json"}, io.Discard, 1},
		"graph":              {[]string{"graph", "--source", files + "old-names.json"}, io.Discard, 0},
		"graph unreadable":   {[]string{"graph", "--source", "missing.json"}, io.Discard, 1},
		"graph output fails": {[]string{"graph", "--source", files + "old-names.json"}, brokenWriter{}, 1},
		"validate":           {[]string{"validate", files + "old-names.json"}, io.Discard, 0},
		"validate unread":    {[]string{"validate", "missing.json"}, io.Discard, 1},
		"validate no file":   {[]string{"validate"}, io.Discard, 2},
		"validate no JSON":   {[]string{"validate", "testdata/script/usage.txtar"}, io.Discard, 3},
		"validate invalid":   {[]string{"validate", files + "bad-target.json"}, io.Discard, 3},
		"validate output":    {[]string{"validate", files + "bad-target.json"}, brokenWriter{}, 1},
		"validate other":     {[]string{"validate", "x.json", "--graph", "y.json"}, io.Discard, 2},
		"icons":              {[]string{"icons", "licenses"}, io.Discard, 0},
		"icons output":       {[]string{"icons", "licenses"}, brokenWriter{}, 1},
		"icons unknown":      {[]string{"icons", "nonsense"}, io.Discard, 2},
		"corrections":        {[]string{"corrections"}, io.Discard, 0},
		"corrections output": {[]string{"corrections"}, brokenWriter{}, 1},
		"corrections extra":  {[]string{"corrections", "KW-01"}, io.Discard, 2},
		"draw no such fix":   {[]string{"draw", "--correction", "KW-999"}, io.Discard, 2},
		"draw bad fix":       {[]string{"draw", "--correction", "KW-10=x"}, io.Discard, 2},
		"draw bad profile":   {[]string{"draw", "--compat", "x"}, io.Discard, 2},
		"doctor bad engine":  {[]string{"doctor", "--engine", "x"}, io.Discard, 2},
		"doctor output":      {[]string{"doctor", "--engine", "auto"}, brokenWriter{}, 1},
		"unexpected operand": {[]string{"version", "extra"}, io.Discard, 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stderr strings.Builder
			got := Main(t.Context(), tt.args, tt.stdout, &stderr)
			if got != tt.want {
				t.Errorf("exit code = %d, want %d; stderr:\n%s", got, tt.want, &stderr)
			}
			if got != 0 && stderr.Len() == 0 {
				t.Errorf("exit code %d with stderr %q", got, &stderr)
			}
		})
	}
}

// An interrupt has a code of its own, whatever fails because of it.
func TestInterrupted(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr strings.Builder
	if code := Main(ctx, []string{"graph", "--source", "../validate/testdata/broken/old-names.json"}, &stdout, &stderr); code != ExitInterrupted {
		t.Errorf("exit code %d", code)
	}
	if stdout.Len() > 0 || stderr.String() != "Interrupted.\n" {
		t.Errorf("stdout %q, stderr %q", &stdout, &stderr)
	}
}

type panickingWriter struct{}

func (panickingWriter) Write([]byte) (int, error) { panic("a bug") }

func TestPanic(t *testing.T) {
	t.Parallel()
	var stderr strings.Builder
	if code := Main(t.Context(), []string{"version"}, panickingWriter{}, &stderr); code != ExitFailure {
		t.Errorf("exit code %d", code)
	}
	if text := stderr.String(); !strings.Contains(text, "internal error: a bug\nThis is a bug in gocasso.") {
		t.Error(text)
	}
}

// TestHelp compares the help of all commands with a file, so that a change of
// flags is seen in review: they are part of the public interface. Set
// UPDATE_SCRIPTS=1 to rewrite it.
func TestHelp(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	var add func(cmd *cobra.Command)
	add = func(cmd *cobra.Command) {
		b.WriteString("=== " + cmd.CommandPath())
		if cmd.Hidden {
			b.WriteString(" (hidden)")
		}
		b.WriteString("\n" + cmd.LocalFlags().FlagUsages())
		cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Hidden {
				b.WriteString("      --" + f.Name + " (hidden)\n")
			}
		})
		for _, sub := range cmd.Commands() {
			add(sub)
		}
	}
	add(NewRootCommand())
	const golden = "testdata/help.txt"
	if os.Getenv("UPDATE_SCRIPTS") != "" {
		if err := os.WriteFile(golden, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("the flags changed; if that is wanted, run with UPDATE_SCRIPTS=1:\n%s", &b)
	}
}

// TestNotices checks that the binary has the current terms.
func TestNotices(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../../THIRD_PARTY_NOTICES.md")
	if err != nil {
		t.Fatal(err)
	}
	_, text, _ := strings.Cut(string(source), "\n## 1. ")
	text, _, _ = strings.Cut(text, "\n## 2. ")
	if !strings.HasSuffix(licenceText(true), "\n\n# "+text) || len(text) < 5000 {
		t.Error("notices_gen.md is stale: run go generate ./tools/docgen")
	}
	if text := licenceText(false); !strings.Contains(text, "has no icons") || !strings.Contains(text, "SIL OPEN FONT LICENSE") {
		t.Error(text)
	}
}
