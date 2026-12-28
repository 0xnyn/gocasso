package enrich

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

func TestCorrectionTable(t *testing.T) {
	t.Parallel()
	all := AllCorrections()
	if !slices.IsSortedFunc(all, func(a, b CorrectionInfo) int { return int(a.ID) - int(b.ID) }) {
		t.Error("the table is not in order")
	}
	var optional []string
	for i, c := range all {
		if c.Summary == "" || i > 0 && c.ID == all[i-1].ID {
			t.Errorf("bad entry %+v", c)
		}
		if c.Optional {
			optional = append(optional, c.ID.String())
		}
		if DefaultCorrections().Has(c.ID) == c.Optional {
			t.Errorf("%s: optional and in the default set", c.ID)
		}
	}
	// None waits for a decision; project/decisions says how those that did were made.
	if got := strings.Join(optional, " "); got != "" {
		t.Errorf("optional: %s", got)
	}
}

func TestParseCorrections(t *testing.T) {
	t.Parallel()
	def := DefaultCorrections()
	for _, c := range []struct {
		profile  string
		settings []string
		want     Corrections
	}{
		{"", nil, def},
		{"default", nil, def},
		{"TerraVision", nil, CompatCorrections()},
		{"default", []string{"KW-03=off"}, def.Without(KW03)},
		{"", []string{"kw3=off", "KW10=off", "kw3"}, def.Without(KW10)},
		{"terravision", []string{"kw3", "KW-05=on"}, Corrections{}.With(KW03, KW05)},
		{"terravision", []string{"KW-194 = ON"}, Corrections{}.With(KW194)},
		{"", []string{"KW-10=off", "KW-10=on"}, def},
	} {
		got, err := ParseCorrections(c.profile, c.settings...)
		if err != nil || got != c.want {
			t.Errorf("ParseCorrections(%q, %q) = %v, %v, want %v", c.profile, c.settings, got.IDs(), err, c.want.IDs())
		}
	}
	for _, c := range [][]string{
		{"other"}, {"", "KW-02"}, {"", "KW-999"}, {"", "10"}, {"", "KW-10=maybe"}, {"", "KW--10"}, {"", ""},
	} {
		if got, err := ParseCorrections(c[0], c[1:]...); err == nil {
			t.Errorf("ParseCorrections(%q) = %v, want an error", c, got.IDs())
		}
	}
	set := Corrections{}.With(KW194, KW01, KW81)
	if ids := set.IDs(); !slices.Equal(ids, []Correction{KW01, KW81, KW194}) || set.Len() != 3 {
		t.Errorf("IDs = %v", ids)
	}
}

// Whatever a step was run with shows in the state, and in what is made of it.
func TestCorrectionsLeaveATrace(t *testing.T) {
	t.Parallel()
	st := state(t, `{"graphdict": {}}`)
	step := StepInfo{Name: "x", Run: func(_ context.Context, st *State, _ Env) error {
		if st.Corrects(KW10) {
			st.MarkCorrected(KW10)
		}
		return nil
	}}
	env := Env{Options: DefaultOptions(rules.Common())}
	if err := step.Apply(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	if r := st.CorrectionReport(); len(r.Active)+len(r.Changed) > 0 {
		t.Errorf("without corrections: %+v", r)
	}
	env.Options.Corrections = Corrections{}.With(KW10, KW11)
	if err := step.Apply(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	env.Options.Corrections = Corrections{}
	if err := step.Apply(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	r := st.Clone().CorrectionReport()
	if !slices.Equal(r.Active, []Correction{KW10, KW11}) || !slices.Equal(r.Changed, []Correction{KW10}) {
		t.Errorf("report = %+v", r)
	}
	if st.Corrects(KW10) {
		t.Error("a correction applies after it was switched off")
	}
}

func TestExportLeavesOutWhatIsInferred(t *testing.T) {
	t.Parallel()
	st := state(t, `{"graphdict": {"aws_x.a": ["aws_y.made_up"], "aws_y.made_up": [], "aws_group.b": ["aws_y.made_up"], "aws_group.c": []},
		"original_graphdict": {"aws_x.a": []}, "meta_data": {"aws_y.made_up": {"_inferred": true}},
		"provider_detection": {"primary_provider": "aws"}}`)
	if out := string(Export(st)); !strings.Contains(out, "made_up") {
		t.Errorf("compat export = %s", out)
	}
	st.UseCorrections(Corrections{}.With(KW07))
	out := Export(st)
	v, err := graph.DecodeJSON(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(v.(*graph.Dict).Keys(), " "); got != "aws_group.c aws_x.a" || strings.Contains(string(out), "made_up") {
		t.Errorf("export = %s", out)
	}
	if !st.Graph.Has("aws_y.made_up") {
		t.Error("the export changed the state")
	}
}
