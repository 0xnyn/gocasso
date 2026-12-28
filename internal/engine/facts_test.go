package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/overlay"
)

// changes is a plan that also deletes a resource whose block is gone from the
// code, so that Terraform's graph does not have it. The reference stops there.
func changes() engine.Input {
	dir := filepath.Join("testdata", "changes")
	return engine.Input{
		Source: dir, PlanFile: filepath.Join("..", "..", "testdata", "overlay", "plans", "mixed.json"), GraphFile: filepath.Join(dir, "graph.dot"),
	}
}

func TestPageFacts(t *testing.T) {
	t.Parallel()
	st, _ := compile(t, changes(), engine.DefaultOptions())
	if st.Graph.Has("aws_sqs_queue.retired") {
		t.Error("the deleted queue is in the graph")
	}
	plans := filepath.Join("..", "..", "testdata", "overlay", "plans")
	page, notes, err := engine.NewPage(t.Context(), st, engine.PageOptions{
		Changes: true, StateFile: filepath.Join(plans, "mixed-state.json"), Drift: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, o := range page.Overlays {
		ids = append(ids, o.ID)
	}
	if got, want := strings.Join(ids, " "), strings.Join([]string{overlay.PlanID, overlay.StateID, overlay.DriftID}, " "); got != want {
		t.Errorf("overlays %s, want %s", got, want)
	}
	text := strings.Join(notes, "\n")
	for _, want := range []string{
		"the plan: 1 to create, 1 to update, 2 to replace, 1 to delete",
		"changes to resources that are not in the diagram: aws_lambda_permission.allow_s3 (replace), " +
			"aws_s3_bucket_notification.upload_notification (create), aws_sqs_queue.retired (delete)", // two of hidden types, one without a block
		"compared with the state: ",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	drawn, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"html"}, Page: page})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if !strings.Contains(string(drawn.Files["html"]), `"`+id+`"`) {
			t.Errorf("the page has no %s", id)
		}
	}
}

// A database is drawn as the variant for its engine. It is in the diagram, so it
// must not be among the changes that are not.
func TestChangesOfAVariant(t *testing.T) {
	t.Parallel()
	st, _ := compile(t, plans("hybrid_network"), engine.DefaultOptions())
	_, notes, err := engine.NewPage(t.Context(), st, engine.PageOptions{Changes: true})
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(notes, "\n"); !strings.Contains(text, "the plan: 60 to create") || strings.Contains(text, "aws_db_instance.orders") {
		t.Error(text)
	}
}

// TerraVision says "Key is not in container" of a resource that the plan deletes.
func TestDeletedHasNoAttributes(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "examples", "08-interactive-html-overlays", "infra")
	_, report := compile(t, engine.Input{Source: dir, PlanFile: filepath.Join(dir, "plan.json"), GraphFile: filepath.Join(dir, "graph.dot")}, engine.DefaultOptions())
	text := strings.Join(report.Messages(true), "\n")
	if !strings.Contains(text, "aws_instance.worker[1] is drawn without its attributes, because the plan is going to delete it") || strings.Contains(text, "container") {
		t.Error(text)
	}
}

func TestPageFactsErrors(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "g.tvg.json")
	if err := os.WriteFile(file, []byte(`{"aws_sqs_queue.q": []}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := compile(t, engine.Input{Source: file}, engine.DefaultOptions())
	for text, opt := range map[string]engine.PageOptions{
		"need a Terraform plan": {Changes: true},
		"needs a state file":    {Drift: true},
		"read costs":            {CostFile: "missing.json"},
	} {
		if _, _, err := engine.NewPage(t.Context(), st, opt); err == nil || !strings.Contains(err.Error(), text) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestExplain(t *testing.T) {
	t.Parallel()
	opt := engine.DefaultOptions()
	opt.Explain = true
	st, report := compile(t, changes(), opt)
	plain, other := compile(t, changes(), engine.DefaultOptions())
	same, err := engine.ExportGraph(st, false)
	if err != nil {
		t.Fatal(err)
	}
	if want, err := engine.ExportGraph(plain, false); err != nil || string(want) != string(same) {
		t.Errorf("recording the history changes the graph: %v", err)
	}
	if text, err := engine.Explain(report, "aws_s3_bucket.uploads"); err != nil || !strings.Contains(text, "Status: in the ") {
		t.Errorf("%v\n%s", err, text)
	}
	if _, err := engine.Explain(report, "aws_s3_bucket.upload"); err == nil || !strings.Contains(err.Error(), "similar: aws_s3_bucket.uploads") {
		t.Error(err)
	}
	if _, err := engine.Explain(other, "aws_s3_bucket.uploads"); err == nil {
		t.Error("an answer without a history")
	}

	opt.Simplified = true
	_, report = compile(t, changes(), opt)
	if text, err := engine.Explain(report, "aws_iam_role.lambda_role"); err != nil || !strings.Contains(text, "simplify") {
		t.Errorf("%v\n%s", err, text)
	}
}
