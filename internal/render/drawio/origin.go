package drawio

import (
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
)

// Origin says how a file was made, for a later update.
type Origin struct {
	// Settings are the choices that shape the picture, by name. This package only
	// keeps them.
	Settings map[string]string
	// Source tells the project from others; "" if that is not known.
	Source string
}

// Existing is what a file says about its last export.
type Existing struct {
	Origin
	// Timestamp is that in the footer; "" without one.
	Timestamp string
}

// Inspect reads what is needed of a file before it is updated. It fails for a file
// that [Merge] cannot update.
func Inspect(data []byte) (Existing, error) {
	p, err := readPage(data)
	if err != nil {
		return Existing{}, err
	}
	s, err := p.readSnapshot()
	if s == nil || err != nil {
		return Existing{}, err
	}
	return Existing{Origin: Origin{Settings: s.Settings, Source: s.Source}, Timestamp: s.timestamp()}, nil
}

// timestamp finds the time in the footer: the text after the one that names it.
func (s *snapshot) timestamp() string {
	found := false
	for _, r := range s.Cells {
		if !strings.HasPrefix(r.ID, "footer/text") {
			continue
		}
		if found {
			return html.UnescapeString(r.Value)
		}
		found = r.Value == "Timestamp:"
	}
	return ""
}

// ForeignError says that a file seems to be the diagram of another project, so
// that an update would replace all that is in it.
type ForeignError struct {
	// Matched is how many of the Old resources in the file are among the New ones of
	// the export.
	Matched, Old, New int
	// Was and Is are examples of the resources in the file and in the export.
	Was, Is []string
}

func (e *ForeignError) Error() string {
	matched := "none"
	if e.Matched > 0 {
		matched = fmt.Sprintf("only %d", e.Matched)
	}
	text := fmt.Sprintf("it looks like the diagram of another project: %s of its %d resources (%s) is among the %d that would be drawn (%s), compared by type and name",
		matched, e.Old, examples(e.Was, e.Old), e.New, examples(e.Is, e.New))
	if e.Matched > 0 {
		text += ", and it was made from another source"
	}
	return text
}

func examples(names []string, of int) string {
	text := strings.Join(names, ", ")
	if len(names) < of {
		text += ", ..."
	}
	return text
}

// foreign returns a [ForeignError] if none of the resources in the file is in the
// export, or fewer than one in ten and the file is from another source. The tenth
// is of the smaller diagram, so growing or shrinking a project does not count.
func (m *merger) foreign() error {
	was, is := map[string]bool{}, map[string]bool{}
	if m.snap != nil {
		for _, r := range m.snap.Cells {
			addIdentity(was, r.ID, r.Parent)
		}
	} else {
		for _, n := range m.old.cells {
			addIdentity(was, n.id, n.parent())
		}
	}
	for _, n := range m.export.cells {
		addIdentity(is, n.id, n.parent())
	}
	if len(was) == 0 {
		return nil // nothing to lose
	}
	matched := 0
	for name := range was {
		if is[name] {
			matched++
		}
	}
	elsewhere := m.snap != nil && m.snap.Source != "" && m.opts.Origin.Source != "" && m.snap.Source != m.opts.Origin.Source
	if matched > 0 && (!elsewhere || 10*matched >= min(len(was), len(is))) {
		return nil
	}
	return &ForeignError{Matched: matched, Old: len(was), New: len(is), Was: some(was), Is: some(is)}
}

func some(names map[string]bool) []string {
	var list []string
	for name := range names {
		list = append(list, name)
	}
	slices.Sort(list)
	return list[:min(3, len(list))]
}

var (
	// instance matches the index of a resource, and the number of a copy.
	instance = regexp.MustCompile(`\[[^\]]*\]|[~#][0-9]+`)
	// everywhere matches what diagrams of unrelated projects have in common: the
	// users, the internet, zones, regions and gocasso's own groups.
	everywhere = regexp.MustCompile(`^(tv_[a-z]+_(users|users_icon|internet|az|zone|region|onprem)|(aws|azurerm|google|gcp|tv_[a-z]+)_(group|account))\.`)
)

// addIdentity adds the type and name of a resource. Modules and indexes are left
// out, because code is often moved into a module, or given a count.
func addIdentity(to map[string]bool, id, parent string) {
	name, ok := strings.CutPrefix(id, "resource:")
	if !ok || strings.HasPrefix(id, parent+"/") {
		return
	}
	parts := strings.Split(instance.ReplaceAllString(name, ""), ".")
	name = strings.Join(parts[max(0, len(parts)-2):], ".")
	if !everywhere.MatchString(name) {
		to[name] = true
	}
}
