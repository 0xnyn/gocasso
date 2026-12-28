package overlay

import (
	"cmp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Overlay is what one source knows about resources.
type Overlay struct {
	// ID is a short name that is unique among the overlays of a diagram, such
	// as "deployed"; Title is for people.
	ID, Title string
	// Source says where the facts come from: a file or a program.
	Source string
	// Facts are sorted by address. An address may have one fact only per Match.
	Facts []Fact
	// Loose are rows that name no resource, such as a finding about a file.
	Loose []Row
	// Complete is set if every resource that exists has a fact, so that one
	// without says something: it is not deployed.
	Complete bool
}

// Fact is what a source says about one address.
type Fact struct {
	// Address is a Terraform address as the source writes it.
	Address string
	// Match says how exact the address is.
	Match Match
	// Badge marks the nodes that show the resource. The zero value is none.
	Badge Badge
	// Rows are the details.
	Rows []Row
}

// Match says which resources an address means.
type Match int

// The ways to match.
const (
	// ByInstance is one resource instance: module.a["x"].aws_subnet.b[0].
	ByInstance Match = iota
	// ByResource also takes an address without index for all instances of the
	// resource. Module keys may be missing too.
	ByResource
	// ByName ignores the module and all indexes: only type and name are known.
	ByName
)

// Row is a detail of a fact.
type Row struct {
	// Label names the row: an attribute or a rule.
	Label string
	// Text is the content for people. Value is set instead for structured data.
	Text  string
	Value graph.Value
	// Severity is [None] for plain details.
	Severity Severity
	// Link is an https address with more information, or "".
	Link string
	// Where is a place in the source code, file:line, or "".
	Where string
}

// Badge is a small mark on a node: a number in a colour.
type Badge struct {
	Count    int
	Severity Severity
}

// Add returns the badge for both together.
func (b Badge) Add(o Badge) Badge {
	return Badge{Count: b.Count + o.Count, Severity: max(b.Severity, o.Severity)}
}

// Severity says how bad a finding is. Higher is worse.
type Severity int

// The severities.
const (
	// None is for what is no finding.
	None Severity = iota
	// Unrated is a finding whose source does not say.
	Unrated
	// Low to Critical are the usual four levels.
	Low
	Medium
	High
	Critical
)

// String returns the upper-case name.
func (s Severity) String() string {
	switch s {
	case None:
		return "NONE"
	case Unrated:
		return "UNRATED"
	case Low:
		return "LOW"
	case Medium:
		return "MEDIUM"
	case High:
		return "HIGH"
	case Critical:
		return "CRITICAL"
	}
	return "UNRATED"
}

// ParseSeverity reads the names that scanners use; anything else is Unrated.
func ParseSeverity(s string) Severity {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "CRITICAL":
		return Critical
	case "HIGH", "ERROR":
		return High
	case "MEDIUM", "MODERATE", "WARNING":
		return Medium
	case "LOW", "NOTE", "INFO":
		return Low
	}
	return Unrated
}

// Rows returns the number of details in the overlay, those without an address
// included.
func (o Overlay) Rows() int {
	n := len(o.Loose)
	for _, f := range o.Facts {
		n += len(f.Rows)
	}
	return n
}

// Placed is an overlay on a diagram. All lists are sorted.
type Placed struct {
	// Nodes holds what to show on each drawn node: the facts about every
	// resource it stands for, with the address changed to the resource's own.
	Nodes map[string][]Fact
	// Resources is the same by address, drawn or not.
	Resources map[string][]Fact
	// Undrawn are the addresses in Resources that no node shows.
	Undrawn []string
	// Unknown are facts about addresses that the code does not have.
	Unknown []Fact
	// Missing are resources without a fact, for a complete overlay.
	Missing []string
}

// Badge is the mark for a node.
func (p Placed) Badge(node string) Badge {
	var b Badge
	seen := map[Row]bool{}
	for _, f := range p.Nodes[node] {
		if f.Match != ByName {
			b = b.Add(f.Badge)
			continue
		}
		// One finding that fits several resources of a node is one finding.
		n := 0
		for _, r := range f.Rows {
			if !seen[r] {
				seen[r] = true
				n++
			}
		}
		if n > 0 && f.Badge.Count > 0 {
			b = b.Add(Badge{Count: n, Severity: f.Badge.Severity})
		}
	}
	return b
}

// Place finds the resources and nodes that the facts of an overlay are about.
func (x *Index) Place(o Overlay) Placed {
	p := Placed{Nodes: map[string][]Fact{}, Resources: map[string][]Fact{}}
	for _, f := range o.Facts {
		addresses := x.Resources(f.Address, f.Match)
		if len(addresses) == 0 {
			p.Unknown = append(p.Unknown, f)
			continue
		}
		for _, a := range addresses {
			own := f
			own.Address = a
			p.Resources[a] = append(p.Resources[a], own)
			for _, node := range x.Nodes(a) {
				p.Nodes[node] = append(p.Nodes[node], own)
			}
		}
	}
	for a := range p.Resources {
		if len(x.Nodes(a)) == 0 {
			p.Undrawn = append(p.Undrawn, a)
		}
	}
	slices.Sort(p.Undrawn)
	if o.Complete {
		for _, a := range x.resources {
			if len(p.Resources[a]) == 0 && x.deployable(a) {
				p.Missing = append(p.Missing, a)
			}
		}
	}
	for _, facts := range p.Nodes {
		slices.SortStableFunc(facts, func(a, b Fact) int { return cmp.Compare(a.Address, b.Address) })
	}
	slices.SortStableFunc(p.Unknown, func(a, b Fact) int { return cmp.Compare(a.Address, b.Address) })
	return p
}
