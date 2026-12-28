package rules_test

import (
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// TestCounts states the sizes measured by the re-audit, project/spikes/S6, which
// counted them independently of the dump.
func TestCounts(t *testing.T) {
	t.Parallel()
	type counts struct{ config, hybrid, function, consolidated, groups, annotations, forcedOrigin, hidden, names int }
	for name, want := range map[string]counts{
		"aws":   {21, 3, 8, 22, 11, 18, 12, 39, 25},
		"azure": {6, 2, 2, 14, 8, 7, 2, 54, 17},
		"gcp":   {7, 0, 1, 5, 27, 7, 2, 1, 19},
	} {
		p, _ := load(t, name)
		got := counts{
			consolidated: len(p.Tables.ConsolidatedNodes),
			groups:       len(p.Tables.GroupNodes),
			annotations:  len(p.Tables.AutoAnnotations),
			forcedOrigin: len(p.Tables.ForcedOrigin),
			hidden:       len(p.Tables.HideNodes),
			names:        len(p.Tables.NameReplacements),
		}
		for i := range p.Handlers {
			switch p.Handlers[i].Kind() {
			case model.KindConfig:
				got.config++
			case model.KindHybrid:
				got.hybrid++
			case model.KindFunction:
				got.function++
			}
		}
		if got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	if n := len(rules.Transformers()); n != 17 {
		t.Errorf("%d transformers, want 17", n)
	}
}

func TestLookup(t *testing.T) {
	t.Parallel()
	p, err := rules.Lookup("AWS")
	if err != nil || p.Name != "aws" {
		t.Fatalf("Lookup(AWS) = %v, %v", p, err)
	}
	if _, err := rules.Lookup("oci"); err == nil {
		t.Error("no error for an unknown provider")
	}
	if _, err := icons.For("oci"); err == nil {
		t.Error("no error for the icons of an unknown provider")
	}
	// Each caller has its own copy
	p.Handlers[0].Pattern = "changed"
	if again, _ := load(t, "aws"); again.Handlers[0].Pattern == "changed" {
		t.Error("a change shows in the next lookup")
	}
}

func TestBoxLinks(t *testing.T) {
	t.Parallel()
	for _, name := range rules.Names() {
		p, _ := load(t, name)
		minimum, skip := rules.BoxLinks(p, rules.Common())
		if minimum != 3 || !slices.Equal(skip, []string{"shared_services"}) {
			t.Errorf("%s: BoxLinks = %d, %q", name, minimum, skip)
		}
	}
}

func TestDrawPrefixes(t *testing.T) {
	t.Parallel()
	p, _ := load(t, "aws")
	var last []string
	for _, stage := range p.Tables.DrawOrder {
		last = p.Tables.DrawPrefixes(stage)
	}
	if !slices.Equal(last, []string{""}) {
		t.Errorf("last stage draws %q", last)
	}
	if got := p.Tables.DrawPrefixes(model.DrawConsolidatedNodes)[0]; got != "aws_route53" {
		t.Errorf("first consolidated prefix is %s", got)
	}
}
