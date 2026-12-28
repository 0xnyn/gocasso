package overlay

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
	"github.com/0xnyn/gocasso/internal/rules"
)

// CostID is the ID of the overlay in a [Costs].
const CostID = "cost"

// infracostVersion is the version of Infracost's JSON that this file was
// written to: outputVersion in its internal/output/output.go.
const infracostVersion = "0.2"

// CostItem is what one resource costs.
type CostItem struct {
	Address string
	// Monthly is nil if no price is known, as opposed to a price of zero.
	Monthly *big.Rat
	// Usage is the part of Monthly that comes from an assumed usage; nil if
	// Infracost does not say.
	Usage *big.Rat
	// NoPrice are the components for which Infracost found no price. Monthly
	// does not have them.
	NoPrice []string
	// NoUsage are the components that are billed by usage for which none was
	// given. Monthly does not have them either.
	NoUsage []string
}

// Costs are the results of Infracost.
type Costs struct {
	Overlay  Overlay
	Currency string
	// Items are sorted by address.
	Items []CostItem
	// Total is the total that Infracost gives, or else the sum of Items; nil if
	// nothing has a price.
	Total *big.Rat
	// Unsupported are the types that Infracost has no prices for, with the
	// number of resources of each.
	Unsupported map[string]int
	// Notes are sentences for the user about what the numbers leave out.
	Notes []string
}

// The parts of Infracost's JSON that are used. Numbers are decimals in strings,
// or null.
type (
	infracostRoot struct {
		Version  string  `json:"version"`
		Currency string  `json:"currency"`
		Total    *amount `json:"totalMonthlyCost"`
		Projects []struct {
			Name      string `json:"name"`
			Breakdown *struct {
				Resources []infracostResource `json:"resources"`
				Free      []infracostResource `json:"freeResources"`
			} `json:"breakdown"`
		} `json:"projects"`
		Summary struct {
			Unsupported map[string]int `json:"unsupportedResourceCounts"`
		} `json:"summary"`
	}
	infracostResource struct {
		Name       string               `json:"name"`
		Monthly    *amount              `json:"monthlyCost"`
		Usage      *amount              `json:"monthlyUsageCost"`
		Components []infracostComponent `json:"costComponents"`
		Parts      []infracostResource  `json:"subresources"`
	}
	infracostComponent struct {
		Name          string  `json:"name"`
		Unit          string  `json:"unit"`
		Quantity      *amount `json:"monthlyQuantity"`
		Monthly       *amount `json:"monthlyCost"`
		UsageBased    bool    `json:"usageBased"`
		PriceNotFound bool    `json:"priceNotFound"`
	}
	// amount is an exact decimal, written as a string or as a number.
	amount struct{ big.Rat }
)

func (a *amount) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	// Rat would build a number of any size out of a large exponent.
	if len(text) > 100 || strings.ContainsAny(text, "eE/xXpP_") {
		return fmt.Errorf("%.40s is not an amount", text)
	}
	if _, ok := a.SetString(text); !ok {
		return fmt.Errorf("%q is not an amount", text)
	}
	return nil
}

func (a *amount) rat() *big.Rat {
	if a == nil {
		return nil
	}
	return &a.Rat
}

// plus adds amounts that may be unknown: nil and nil is nil.
func plus(a, b *big.Rat) *big.Rat {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return new(big.Rat).Add(a, b)
}

// ReadCosts reads the output of infracost breakdown --format json. The name is
// for messages. Text in it goes through the redactor.
//
// Several projects in one file are added up, as the diagram does not know them
// apart; Notes says so.
func ReadCosts(name string, data []byte, r *redact.Redactor) (Costs, error) {
	fail := func(err error) (Costs, error) {
		return Costs{}, fmt.Errorf("cannot read the costs in %s: %w", name, err)
	}
	var root infracostRoot
	if err := json.Unmarshal([]byte(strings.TrimPrefix(string(data), "\ufeff")), &root); err != nil {
		return fail(notThe("the output of infracost breakdown --format json", err))
	}
	if root.Projects == nil || root.Version == "" {
		return fail(errors.New("it is not the output of infracost breakdown --format json"))
	}
	c := Costs{Currency: cmp.Or(root.Currency, "USD"), Unsupported: root.Summary.Unsupported}
	if major, _, _ := strings.Cut(root.Version, "."); major != "0" {
		return fail(fmt.Errorf("its format version is %s; known is %s", root.Version, infracostVersion))
	}
	if root.Version != infracostVersion {
		c.Notes = append(c.Notes, fmt.Sprintf("the costs have format version %s, but %s is expected; some may be missing", root.Version, infracostVersion))
	}
	items, rows := map[string]*CostItem{}, map[string][]Row{}
	projects := 0
	for _, p := range root.Projects {
		if p.Breakdown == nil {
			c.Notes = append(c.Notes, fmt.Sprintf("Infracost has no costs for the project %s", r.Text(p.Name)))
			continue
		}
		projects++
		for _, res := range append(slices.Clone(p.Breakdown.Resources), p.Breakdown.Free...) {
			if res.Name == "" {
				continue
			}
			it := items[res.Name]
			if it == nil {
				it = &CostItem{Address: res.Name}
				items[res.Name] = it
			}
			monthly := costOf(res, "", it, func(label string, x infracostComponent) {
				rows[res.Name] = append(rows[res.Name], Row{Label: r.Text(label), Text: r.Text(x.text(c.Currency))})
			})
			it.Monthly = plus(it.Monthly, monthly)
			it.Usage = plus(it.Usage, res.Usage.rat())
		}
	}
	if projects > 1 {
		c.Notes = append(c.Notes, fmt.Sprintf("the costs are the sum of %d projects", projects))
	}
	noPrice, noUsage := 0, 0
	for _, it := range items {
		c.Items = append(c.Items, *it)
		noPrice += min(len(it.NoPrice), 1)
		noUsage += min(len(it.NoUsage), 1)
	}
	slices.SortFunc(c.Items, func(a, b CostItem) int { return cmp.Compare(a.Address, b.Address) })
	if c.Total = root.Total.rat(); c.Total == nil {
		for _, it := range c.Items {
			c.Total = plus(c.Total, it.Monthly)
		}
	}
	if noPrice > 0 {
		c.Notes = append(c.Notes, fmt.Sprintf("Infracost found no price for parts of %d resource(s); the totals do not have them", noPrice))
	}
	if noUsage > 0 {
		c.Notes = append(c.Notes, fmt.Sprintf("parts of %d resource(s) are billed by usage and none was given; the totals do not have them", noUsage))
	}
	if n := len(c.Unsupported); n > 0 {
		c.Notes = append(c.Notes, fmt.Sprintf("Infracost does not support %d resource type(s) of this project", n))
	}
	c.Overlay = Overlay{ID: CostID, Title: "Cost", Source: "infracost"}
	for _, it := range c.Items {
		f := Fact{Address: it.Address, Rows: []Row{{Label: "Monthly", Text: money(it.Monthly, c.Currency)}}}
		if it.Usage != nil && it.Usage.Sign() != 0 {
			f.Rows = append(f.Rows, Row{Label: "Of that by usage", Text: money(it.Usage, c.Currency)})
		}
		f.Rows = append(f.Rows, rows[it.Address]...)
		c.Overlay.Facts = append(c.Overlay.Facts, f)
	}
	return c, nil
}

// costOf returns the monthly cost of a resource and notes what has none. The
// cost that Infracost gives for the whole counts; the parts are added up only if
// there is none.
func costOf(res infracostResource, prefix string, it *CostItem, row func(string, infracostComponent)) *big.Rat {
	var sum *big.Rat
	for _, x := range res.Components {
		label := prefix + x.Name
		switch {
		case x.PriceNotFound:
			it.NoPrice = append(it.NoPrice, label)
		case x.Monthly == nil:
			it.NoUsage = append(it.NoUsage, label)
		}
		if !x.PriceNotFound {
			sum = plus(sum, x.Monthly.rat())
		}
		row(label, x)
	}
	for _, part := range res.Parts {
		sum = plus(sum, costOf(part, prefix+part.Name+": ", it, row))
	}
	if res.Monthly != nil {
		return res.Monthly.rat()
	}
	return sum
}

func (x infracostComponent) text(currency string) string {
	switch {
	case x.PriceNotFound:
		return "price not found"
	case x.Monthly == nil:
		return "depends on usage"
	}
	text := money(x.Monthly.rat(), currency)
	if x.Quantity != nil {
		quantity := x.Quantity.FloatString(4)
		quantity = strings.TrimSuffix(strings.TrimRight(quantity, "0"), ".")
		text += " (" + strings.TrimSpace(quantity+" "+x.Unit) + ")"
	}
	return text
}

// money writes an amount: $1,361.31, or 12.00 EUR.
func money(v *big.Rat, currency string) string {
	if v == nil {
		return "unknown"
	}
	text := v.FloatString(2)
	if v.Sign() > 0 && text == "0.00" {
		return "less than " + withCurrency("0.01", currency)
	}
	whole, cents, _ := strings.Cut(text, ".")
	for i := len(whole) - 3; i > 0 && whole[i-1] != '-'; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return withCurrency(whole+"."+cents, currency)
}

func withCurrency(text, currency string) string {
	if currency != "USD" {
		return text + " " + currency
	}
	if rest, negative := strings.CutPrefix(text, "-"); negative {
		return "-$" + rest
	}
	return "$" + text
}

// short is an amount for a mark: whole units, from ten thousand on in thousands.
func short(v *big.Rat, currency string) string {
	f, _ := v.Float64()
	text := fmt.Sprintf("%.0f", f)
	switch {
	case f > 0 && f < 1:
		text = "<1"
	case f >= 10_000:
		text = fmt.Sprintf("%.0fk", f/1000)
	}
	if currency == "USD" {
		return "$" + text
	}
	return text + " " + currency
}

// NodeCost is the cost of what a node stands for or holds.
type NodeCost struct {
	// Monthly is nil if nothing has a price.
	Monthly *big.Rat
	// Resources is the number of resources with a price in it.
	Resources int
	// Incomplete is set if parts have no price or depend on a usage that is not
	// known, so that the real cost is higher.
	Incomplete bool
}

// PlacedCosts are costs on a diagram.
type PlacedCosts struct {
	Placed
	// Own has the cost of the resources that a node shows. If several nodes show
	// one resource, each has all of its cost: do not add them up.
	Own map[string]NodeCost
	// Containers has the total for each box: its own cost and that of all in it,
	// at any depth, each resource counted once. A resource that is drawn in two
	// boxes counts in both, but once in a box around them.
	Containers map[string]NodeCost
	// Drawn is the total of all resources that some node shows; NotDrawn that of
	// the others.
	Drawn, NotDrawn NodeCost

	currency string
}

// Place puts the costs on the nodes of a diagram. The graph says what is in
// which box, and isBox which nodes are boxes: those of the types in the group
// nodes of the provider's tables, whose links are their content.
func (c Costs) Place(x *Index, g *graph.Graph, isBox func(node string) bool) PlacedCosts {
	p := PlacedCosts{Placed: x.Place(c.Overlay), Own: map[string]NodeCost{}, Containers: map[string]NodeCost{}, currency: c.Currency}
	items := map[string]CostItem{}
	for _, it := range c.Items {
		items[Address(it.Address)] = it
	}
	sum := func(addresses []string) NodeCost {
		var n NodeCost
		for _, a := range addresses {
			it := items[a]
			n.Monthly = plus(n.Monthly, it.Monthly)
			if it.Monthly != nil {
				n.Resources++
			}
			n.Incomplete = n.Incomplete || len(it.NoPrice)+len(it.NoUsage) > 0
		}
		return n
	}
	own := map[string][]string{}
	drawn := map[string]bool{}
	for node, facts := range p.Nodes {
		own[node] = addressesOf(facts)
		p.Own[node] = sum(own[node])
		for _, a := range own[node] {
			drawn[a] = true
		}
	}
	for node := range g.All() {
		if !isBox(node) {
			continue
		}
		inside, seen := map[string]bool{}, map[string]bool{node: true}
		for todo := []string{node}; len(todo) > 0; {
			n := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			for _, a := range own[n] {
				inside[a] = true
			}
			if !isBox(n) {
				continue
			}
			for _, child := range g.Get(n).Slice() {
				if !seen[child] {
					seen[child] = true
					todo = append(todo, child)
				}
			}
		}
		if len(inside) > 0 {
			p.Containers[node] = sum(sortedKeys(inside))
		}
	}
	p.Drawn = sum(sortedKeys(drawn))
	var rest []string
	for a := range items {
		if !drawn[a] {
			rest = append(rest, a)
		}
	}
	p.NotDrawn = sum(rest)
	return p
}

func sortedKeys(set map[string]bool) []string {
	var keys []string
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Marks returns the signs for the nodes: the total for a box, the own cost for
// others. Nodes that cost nothing have none.
func (p PlacedCosts) Marks() map[string]Mark {
	marks := map[string]Mark{}
	add := func(node string, n NodeCost, what string) {
		if n.Monthly == nil || n.Monthly.Sign() == 0 {
			if n.Incomplete {
				marks[node] = Mark{Text: "?", Tone: ToneCost, Title: "cost not known"}
			}
			return
		}
		m := Mark{Text: short(n.Monthly, p.currency), Tone: ToneCost, Title: money(n.Monthly, p.currency) + " a month" + what}
		if n.Incomplete {
			m.Text += "+"
			m.Title += ", and more that is not known"
		}
		marks[node] = m
	}
	for node, n := range p.Own {
		add(node, n, "")
	}
	for node, n := range p.Containers {
		add(node, n, " for all in it")
	}
	return marks
}

// BoxesOf returns the test for [Costs.Place]: whether a node of the state is of
// a type that is drawn as a box.
func BoxesOf(st *enrich.State) func(node string) bool {
	types := map[string]bool{}
	if p, err := rules.Lookup(providerOf(st)); err == nil {
		for _, t := range p.Tables.GroupNodes {
			types[t] = true
		}
	}
	return func(node string) bool { return types[graph.TypeOf(node)] }
}

// providerOf is the detected provider, or that of most nodes in a graph file.
func providerOf(st *enrich.State) string {
	if name := st.Provider(); name != "" || st.Graph == nil {
		return name
	}
	p, _ := graph.ProviderOfGraph(st.Graph) // "" on an error, for which there are no rules
	return string(p)
}
