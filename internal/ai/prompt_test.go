package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

const recorded = "../../testdata/ai"

// stateOf makes a state from tfdata in JSON.
func stateOf(t *testing.T, tfdata string) *enrich.State {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(tfdata))
	if err != nil {
		t.Fatal(err)
	}
	st, err := enrich.FromDict(v.(*graph.Dict))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func project(t *testing.T, name string) (st *enrich.State, dir string) {
	t.Helper()
	dir = filepath.Join(recorded, "projects", name)
	data, err := os.ReadFile(filepath.Join(dir, "tfdata.json")) //nolint:gosec // our own test data
	if err != nil {
		t.Fatal(err)
	}
	return stateOf(t, string(data)), dir
}

// The prompt is the reference's, byte for byte, for every golden case and for
// projects with difficult READMEs and too many comments. See record.py.
func TestPromptParity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(recorded, "prompts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]struct {
		SHA256     string
		Characters int
		Context    string
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	whole := map[string]string{"aws/wordpress": "aws", "azure/azure-vm-vmss": "azure", "gcp/gcp-us2-igm": "gcp"}
	check := func(name string, st *enrich.State, dir string) {
		t.Helper()
		got, err := newPrompt(st, dir, true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w, ok := want[name]
		if !ok {
			t.Fatalf("%s is not recorded", name)
		}
		delete(want, name)
		if context := contextBlock(st, dir, &redact.Redactor{}, true); context != w.Context {
			t.Errorf("%s: context differs:\n%s\nwant:\n%s", name, context, w.Context)
		}
		sum := sha256.Sum256([]byte(got))
		if hex.EncodeToString(sum[:]) != w.SHA256 {
			t.Errorf("%s: prompt differs; %d characters, want %d", name, utf8.RuneCountInString(got), w.Characters)
		}
		if provider := whole[name]; provider != "" {
			text, err := os.ReadFile(filepath.Join(recorded, "prompt-"+provider+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			if got != string(text) {
				t.Errorf("%s: prompt is not that in prompt-%s.txt", name, provider)
			}
		}
	}

	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		st, err := c.State(paritytest.LastStep + 1)
		if err != nil {
			t.Fatal(err)
		}
		cases[i] = nil // it keeps all states in memory
		check(c.Name, st, "")
	}
	for _, name := range []string{"small", "long-readme", "many-comments", "no-edges", "gcp-empty"} {
		st, dir := project(t, name)
		check("projects/"+name, st, dir)
	}
	if len(want) > 0 {
		t.Errorf("recorded but not compared: %d prompts", len(want))
	}
}

// Within the limit the default context is the reference's, too.
func TestContextWithinTheLimitIsUnchanged(t *testing.T) {
	for _, name := range []string{"small", "no-edges", "gcp-empty"} {
		st, dir := project(t, name)
		got := contextBlock(st, dir, &redact.Redactor{}, false)
		if want := contextBlock(st, dir, nil, true); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
		}
	}
}

// A long README pushes all comments out of the reference's context. Here every
// section keeps its share.
func TestLongReadmeLeavesRoomForComments(t *testing.T) {
	st, dir := project(t, "long-readme")
	const comment = "aws_lambda_function.api: Processes incoming SQS order messages"
	if old := contextBlock(st, dir, nil, true); strings.Contains(old, comment) {
		t.Fatal("the fixture does not show the problem")
	}
	got := contextBlock(st, dir, &redact.Redactor{}, false)
	for _, want := range []string{comment, "### Project Comments\nOrder stack", "app=orders", "Line 100 of", cutMark} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the context", want)
		}
	}
	if n := utf8.RuneCountInString(got); n > contextLimit || n < contextLimit-100 {
		t.Errorf("the context has %d characters, want almost %d", n, contextLimit)
	}

	st, dir = project(t, "many-comments")
	got = contextBlock(st, dir, &redact.Redactor{}, false)
	if n := utf8.RuneCountInString(got); n > contextLimit {
		t.Errorf("the context has %d characters", n)
	}
	for _, want := range []string{"queue number 0\n", "note 0\n", "Text readme", "i=0"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the context", want)
		}
	}
}

func TestFitNeverExceedsTheLimit(t *testing.T) {
	for a := 0; a < 9000; a += 1700 {
		for b := 0; b < 9000; b += 1300 {
			sections := []section{
				{strings.Repeat("é", a), 2000, 3},
				{strings.Repeat("x\n", b/2), 3000, 1},
				{strings.Repeat("y", 1234), 1500, 2},
				{strings.Repeat("z", b), 1000, 4},
			}
			fit(sections, contextLimit)
			total := 6
			for _, s := range sections {
				total += utf8.RuneCountInString(s.text)
			}
			if total > contextLimit {
				t.Errorf("%d and %d give %d characters", a, b, total)
			}
		}
	}
}

// Each actor offered has an icon and is not a box, whose links would be its
// content.
func TestActors(t *testing.T) {
	for _, c := range []struct {
		node string
		want []string
	}{
		{"aws_lb.a", []string{
			"tv_aws_client.workstation", "tv_aws_internet.internet", "tv_aws_mobile_client.mobile", "tv_aws_users.users",
		}},
		{"azurerm_lb.a", []string{"tv_azurerm_internet.internet", "tv_azurerm_users.users"}}, // not tv_azure_users, tv_azure_onprem
		{"google_compute_address.a", []string{"tv_gcp_users_icon.users"}},                    // not tv_gcp_internet, tv_gcp_onprem
	} {
		st := &enrich.State{Graph: graph.NewGraph()}
		st.Graph.SetLinks(c.node)
		scope, err := newScope(st)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(scope.actors, c.want) {
			t.Errorf("%s: actors %q, want %q", c.node, scope.actors, c.want)
		}
		prompt, err := NewPrompt(st, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"tv_azure_users.", "tv_gcp_internet.", "onprem."} {
			if strings.Contains(prompt, bad) {
				t.Errorf("%s: the prompt offers %s", c.node, bad)
			}
		}
		st.Graph.SetLinks(c.want[0])
		if scope, _ = newScope(st); slices.Contains(scope.actors, c.want[0]) {
			t.Errorf("%s is offered though the diagram has it", c.want[0])
		}
	}
}

func TestPromptNeedsAGraph(t *testing.T) {
	for _, st := range []*enrich.State{nil, {}, {Graph: graph.NewGraph()}} {
		if _, err := NewPrompt(st, ""); err != ErrEmptyGraph { //nolint:errorlint // exactly this one
			t.Errorf("got %v", err)
		}
	}
}

// What Terraform marks as sensitive, and what looks like a secret, is not in
// the prompt, wherever it appears.
func TestPromptHasNoSecrets(t *testing.T) {
	const marked, token = "hunter2-correct-horse", "ghp_0123456789abcdefghijklmnopqrstuvwxyz"
	dir := t.TempDir()
	readme := fmt.Sprintf("# Shop\nThe database password is %s for now.\nexport API_KEY=abc123def456\nCI uses %s\npostgres://admin:pa55word@db/x\n", marked, token)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(readme), 0o600); err != nil {
		t.Fatal(err)
	}
	st := stateOf(t, `{
		"graphdict": {"aws_db_instance.db": []},
		"meta_data": {"aws_db_instance.db": {"tags": {"app": "shop", "note": "pw `+marked+`", "admin_password": "letmein99"}}},
		"provider_detection": {"primary_provider": "aws"},
		"tf_comments": {"aws_db_instance.db": "Holds orders; log in with `+marked+`"},
		"tf_unattached_comments": ["token = `+token+`", "Team payments"],
		"plandata": {"resource_changes": [{"address": "aws_db_instance.db", "change": {
			"after": {"password": "`+marked+`"}, "after_sensitive": {"password": true}}}]}
	}`)
	prompt, err := NewPrompt(st, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{marked, token, "abc123def456", "pa55word", "letmein99"} {
		if strings.Contains(prompt, secret) {
			t.Errorf("the prompt has %q", secret)
		}
	}
	for _, want := range []string{"# Shop", "Holds orders", "app=shop", "Team payments", redact.Placeholder} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt has no %q", want)
		}
	}
}

// A README that is a link to somewhere else is not sent.
func TestReadmeOutsideTheProject(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "id_rsa")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "README.md")); err != nil {
		t.Skip(err)
	}
	if name, text := readme(dir); text != "" {
		t.Errorf("read %s: %q", name, text)
	}
}
