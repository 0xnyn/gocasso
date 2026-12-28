package label

import (
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// The reference's defaults (Canvas._default_node_attrs), which decide how many
// characters fit on a line.
const (
	defaultFontSize  = 28.0
	defaultNodeWidth = 2.8 // inches
	azureCardWidth   = 3.8 // inches
	pointsPerInch    = 72
)

// Mode says which name of a resource to show.
type Mode int

// The modes. AddressNames is --use-tf-names, ResourceNames --use-resource-names.
const (
	PrettyNames Mode = iota
	AddressNames
	ResourceNames
)

// Options are the user's choices that change labels.
type Options struct {
	Mode Mode
	// FontSize and IconSize are the user's sizes, or 0. They change how many
	// characters fit on a line.
	FontSize, IconSize int
	// Reference gives TerraVision's labels where gocasso corrects them: none for a
	// resource whose name or module has "random" or "empty" in it (KW-123), and a
	// security group that was split called after what it protects as well.
	Reference bool
}

// Labeler writes the labels of one state. It is not safe for concurrent use.
type Labeler struct {
	st     *enrich.State
	common *model.CommonTables
	// by provider name: the tables of the resource's own provider are used
	names map[string]*names
	// variants maps a type to the types that handle_variants makes it from.
	variants                       map[string][]string
	opt                            Options
	placeholders, generic, regions map[string]bool
	brands, tiers, titles          map[string]string
	groups                         map[string]bool // the security groups of the plan; see whole
}

type names struct {
	replacements map[string]string
	acronyms     map[string]bool // lower case
}

// New returns a labeler for a state, whose annotations and metadata it reads.
// provider holds the rules of the state's provider.
func New(st *enrich.State, common *model.Common, provider *rules.Provider, opt Options) (*Labeler, error) {
	t := &common.Tables
	l := &Labeler{
		st: st, common: t, opt: opt,
		names: map[string]*names{}, variants: map[string][]string{},
		placeholders: set(t.PlaceholderNames), generic: set(t.GenericTypes), regions: set(t.RegionTypes),
		brands: dict(t.BrandCasing), tiers: dict(t.TierWords), titles: dict(t.PseudoNodeTitles),
	}
	for _, name := range rules.Names() {
		p, err := rules.Lookup(name)
		if err != nil {
			return nil, err
		}
		n := &names{replacements: dict(p.Tables.NameReplacements), acronyms: map[string]bool{}}
		for _, a := range p.Tables.AcronymsList {
			n.acronyms[strings.ToLower(a)] = a != ""
		}
		l.names[name] = n
	}
	// _variant_sources needs a detected provider, which a graph file lacks.
	if st.ProviderDetection.Len() > 0 {
		for _, v := range provider.Tables.NodeVariants {
			for _, c := range v.Choices {
				if !contains(l.variants[c.Type], v.Type) {
					l.variants[c.Type] = append(l.variants[c.Type], v.Type)
				}
			}
		}
	}
	return l, nil
}

func set(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

func dict(pairs []model.Pair) map[string]string {
	m := make(map[string]string, len(pairs))
	for _, p := range pairs {
		m[p.Key] = p.Value
	}
	return m
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// VariantSources is _variant_sources: the names a node may have had before
// handle_variants renamed it.
func (l *Labeler) VariantSources(node string) []string {
	parts := strings.Split(node, ".")
	if len(parts) < 2 {
		return nil
	}
	n := len(parts)
	var found []string
	for _, original := range l.variants[parts[n-2]] {
		found = append(found, strings.Join(append(append([]string{}, parts[:n-2]...), original, parts[n-1]), "."))
	}
	return found
}

func beforeCopy(name string) string {
	name, _, _ = strings.Cut(name, "~")
	return name
}

// annotated is _annotated_attribute: the value that the update section of the
// annotations sets for an attribute, or nil.
func (l *Labeler) annotated(node, attr string) graph.Value {
	updates := l.st.Annotations.GetDict("update")
	if updates == nil {
		return nil
	}
	all := append([]string{node}, l.VariantSources(node)...)
	var found graph.Value
	take := func(v graph.Value) {
		if d, ok := v.(*graph.Dict); ok {
			if v, ok := d.Lookup(attr); ok {
				found = v
			}
		}
	}
	for key, attrs := range updates.All() {
		prefix, _, pattern := strings.Cut(key, "*")
		if !pattern {
			continue
		}
		for _, n := range all {
			if strings.Contains(n, prefix) {
				take(attrs)
				break
			}
		}
	}
	for i := len(all) - 1; i >= 0; i-- {
		take(updates.Get(beforeCopy(all[i])))
		take(updates.Get(all[i]))
	}
	return found
}

// Node is node_label: the lines on the card of a node.
func (l *Labeler) Node(node string) []string {
	return strings.Split(l.label(node, false), "\n")
}

// Box is node_label for a box: its caption, on one line.
func (l *Labeler) Box(node string) string {
	text := l.label(node, true)
	return strings.Join(strings.Fields(text), " ")
}

func (l *Labeler) label(node string, box bool) string {
	if text, ok := l.custom(node); ok {
		if box {
			return text
		}
		return l.fit(text, 2, provider(node), false)
	}
	return l.Pretty(node, true, box)
}

// custom is the label that the user gave a node.
func (l *Labeler) custom(node string) (text string, ok bool) {
	switch custom := l.annotated(node, "label").(type) {
	case graph.Str, graph.Int, graph.Float, *graph.BigInt:
		text = graph.PyStrip(graph.PyStr(custom))
	}
	return text, text != ""
}

func provider(node string) string { return string(graph.ProviderForResource(node)) }

// chars is _card_chars: how many characters fit on a line of a card.
//
// Its sizes are the reference's, not those of the card that gocasso draws, so
// that labels are broken and cut where the reference does it.
func (l *Labeler) chars(provider string) int {
	font, node := defaultFontSize, defaultNodeWidth
	if l.opt.FontSize > 0 {
		font = float64(l.opt.FontSize)
		node = round1(defaultNodeWidth * font / defaultFontSize)
	}
	if l.opt.IconSize > 0 {
		inches := float64(l.opt.IconSize)/pointsPerInch + 1
		if l.opt.FontSize > 0 {
			inches = max(inches, defaultNodeWidth*font/defaultFontSize)
		}
		node = round1(inches)
	}
	width := node * pointsPerInch * 1.4
	if strings.EqualFold(provider, "azure") {
		width = azureCardWidth * pointsPerInch
	}
	return max(8, int(width/(font*0.55)))
}

var (
	foreachKey  = regexp.MustCompile(`\["([^"]+)"\]`)
	keySplit    = regexp.MustCompile(`[._\-/]+`)
	hclName     = regexp.MustCompile(`^([^\[]*?)(\[.*\])?(~\d+)?$`)
	zoneType    = regexp.MustCompile(`(^|\.)tv_aws_az\.`)
	plainName   = regexp.MustCompile(`^([a-z0-9_]+)(?:\.([A-Za-z0-9_]+))?\n?$`)
	moduleKey   = regexp.MustCompile(`\["?([^"\]]*)"?\]`)
	wordSplit   = regexp.MustCompile(`[_\- ]+`)
	regionSplit = regexp.MustCompile(`[-_\s]+`)
	zoneLetter  = regexp.MustCompile(`^(\d+)([a-zA-Z])\n?$`)
	notAlnum    = regexp.MustCompile(`[^a-z0-9]`)
)

func hcl(node string) string {
	m := hclName.FindStringSubmatch(node)
	if m == nil {
		return node
	}
	return m[1][strings.LastIndex(m[1], ".")+1:] + m[2] + m[3]
}

func foreachWords(node string) string {
	m := foreachKey.FindStringSubmatch(node)
	if m == nil {
		return ""
	}
	return strings.Join(nonEmpty(keySplit.Split(m[1], -1)), " ")
}

func nonEmpty(words []string) []string {
	var out []string
	for _, w := range words {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// deployedName is the name a resource will have, from the plan, for a box.
func (l *Labeler) deployedName(node string) string {
	name := l.st.OriginalMeta.GetDict(node).Get("name")
	if !graph.Truthy(name) {
		// The metadata of a variant is under its former name.
		tail := afterType(node)
		for key, meta := range l.st.OriginalMeta.All() {
			if afterType(key) == tail {
				d, _ := meta.(*graph.Dict)
				name = d.Get("name")
				break
			}
		}
	}
	s, _ := name.(graph.Str)
	if s == graph.Hidden {
		return ""
	}
	return string(s)
}

// afterType is name.split(".", 1)[-1]: the whole name if it has no dot.
func afterType(name string) string {
	if _, tail, ok := strings.Cut(name, "."); ok {
		return tail
	}
	return name
}

// Pretty is pretty_name. title says whether the name of the resource follows
// its type; box captions are not cut or wrapped.
func (l *Labeler) Pretty(node string, title, box bool) string {
	return l.pretty(node, title, box, l.opt.Mode)
}

func (l *Labeler) pretty(node string, showTitle, box bool, mode Mode) string {
	if node == "" {
		return ""
	}
	prov := provider(node)
	switch mode {
	case AddressNames:
		if box {
			return l.wrapAddress(node, 0, prov)
		}
		return l.wrapAddress(node, 2, prov)
	case ResourceNames:
		if box && l.st.OriginalMeta != nil {
			if name := l.deployedName(node); name != "" {
				service := l.pretty(node, false, true, PrettyNames)
				squash := func(s string) string { return notAlnum.ReplaceAllString(strings.ToLower(s), "") }
				if strings.TrimSpace(service) == "" || strings.HasPrefix(squash(name), squash(service)) {
					return name
				}
				return service + "\n" + name
			}
		}
		if !box {
			service := l.pretty(node, false, false, PrettyNames)
			name := l.fit(hcl(node), 1, prov, true)
			if strings.TrimSpace(service) == "" {
				return name
			}
			return l.fit(service, 1, prov, false) + "\n" + name
		}
	case PrettyNames:
	}
	if l.unlabelled(node) {
		return " "
	}
	node = l.whole(node)
	node = zoneType.ReplaceAllString(node, "${1}aws_az.")
	prov = provider(node)
	n := l.names[prov]
	if n == nil {
		return l.unknownProvider(node, showTitle)
	}
	return l.known(node, prov, n, showTitle, box)
}

// unlabelled reports whether a node gets no label: those that only take up space
// and the resources of the random and null providers.
//
// Upstream quirk (KW-123): the words for those types are searched in the whole
// name, so that aws_sqs_queue.random_jobs and all of module.empty_vpc are blank.
func (l *Labeler) unlabelled(node string) bool {
	if !l.opt.Reference {
		node = graph.TypeOf(node) + "."
	}
	return slices.ContainsFunc(l.common.UnlabelledKeywords, func(k string) bool { return strings.Contains(node, k) })
}

// whole returns the security group that a node is a part of, or the node itself.
// The steps split a group into one for each resource that it protects, named
// <group>_<resource>. "ALB This" as the caption of the group alb around the
// service this says less than "ALB", and the resource is in the box anyway.
func (l *Labeler) whole(node string) string {
	if l.opt.Reference || !strings.Contains(graph.TypeOf(node), "security_group") {
		return node
	}
	if l.groups == nil {
		l.groups = map[string]bool{}
		for _, planned := range l.st.NodeList.All() {
			if strings.Contains(graph.TypeOf(planned), "security_group") {
				l.groups[beforeCopy(planned)] = true
			}
		}
	}
	name := beforeCopy(node)
	for i := len(name); i > 0; i = strings.LastIndexByte(name[:i], '_') {
		if l.groups[name[:i]] { // the longest, and a group of that very name first
			return name[:i]
		}
	}
	return node
}

func (l *Labeler) unknownProvider(node string, showTitle bool) string {
	typ, name := l.unknownParts(node, showTitle)
	return strings.TrimPrefix(typ+" "+name, " ")
}

func (l *Labeler) unknownParts(node string, showTitle bool) (typ, name string) {
	simple := beforeCopy(node[strings.LastIndex(node, ".")+1:])
	kind := graph.TypeOf(node)
	if l.regions[kind] {
		return "", formatRegion(simple)
	}
	simple = pyTitle(strings.ReplaceAll(simple, "_", " "))
	if title := l.titles[kind]; title != "" && showTitle {
		return title, simple
	}
	return "", simple
}

// prettyParts is pretty in PrettyNames before anything is cut or wrapped: the
// type and what the name adds to it.
func (l *Labeler) prettyParts(node string, showTitle bool) (typ, name string) {
	if node == "" || l.unlabelled(node) {
		return "", ""
	}
	node = l.whole(node)
	node = zoneType.ReplaceAllString(node, "${1}aws_az.")
	n := l.names[provider(node)]
	if n == nil {
		return l.unknownParts(node, showTitle)
	}
	plain := l.normalize(node)
	m := plainName.FindStringSubmatch(plain)
	if m == nil {
		return "", plain
	}
	if m[1] == "az" && m[2] != "" && !l.placeholders[m[2]] {
		return "", zoneLabel(m[2], n)
	}
	return l.knownParts(node, m, n, showTitle)
}

func (l *Labeler) normalize(node string) string {
	node = strings.ReplaceAll(node, "tv_", "")
	for _, p := range l.common.ProviderPrefixes {
		node = strings.ReplaceAll(node, p.Key, "")
	}
	return strings.ReplaceAll(beforeCopy(graph.NoModuleNoNumberName(node)), "-", "_")
}

func (l *Labeler) known(node, prov string, n *names, showTitle, box bool) string {
	name := l.normalize(node)
	m := plainName.FindStringSubmatch(name)
	if m == nil {
		if r := []rune(name); !box && len(r) > 40 {
			return string(r[:40])
		}
		return name
	}
	if m[1] == "az" && m[2] != "" && !l.placeholders[m[2]] {
		text := zoneLabel(m[2], n)
		if box {
			return text
		}
		return softBreak(text, 21, 40)
	}
	final := strings.TrimSpace(strings.Join(nonEmpty(sliceOf(l.knownParts(node, m, n, showTitle))), " "))
	if !box {
		return l.fit(final, 2, prov, false)
	}
	if strings.HasPrefix(strings.ToLower(final), "group ") {
		return strings.TrimSpace(final[len("group "):]) + " Group"
	}
	return final
}

func sliceOf(a, b string) []string { return []string{a, b} }

// knownParts returns the type of a node, and what its name adds to it. m is the
// match of [plainName].
func (l *Labeler) knownParts(node string, m []string, n *names, showTitle bool) (string, string) {
	module := graph.InnermostModuleName(node)
	key := foreachWords(node)
	typ, instance := m[1], m[2]
	useModule := false
	if l.placeholders[instance] {
		useModule = module != "" && !l.placeholders[module] && l.generic[typ]
		instance = ""
	}
	left, right := resourceLabel(typ, instance, n)
	if useModule {
		cleaned := moduleKey.ReplaceAllString(module, "_${1}")
		words := nonEmpty(wordSplit.Split(cleaned, -1))
		for i, w := range words {
			if t := l.tiers[strings.ToLower(w)]; t != "" {
				words[i] = t
			}
		}
		left, right = strings.Join(words, " "), ""
	}
	left = strings.TrimSpace(strings.ReplaceAll(left, "_", " "))
	right = strings.TrimSpace(strings.ReplaceAll(right, "_", " "))
	if key != "" {
		right = key
	}
	name := ""
	if showTitle {
		name = l.titleCase(right, n, false)
	}
	return joinParts(l.titleCase(left, n, true), name)
}

// resourceLabel is _resolve_resource_label: the type and the instance as text.
func resourceLabel(typ, instance string, n *names) (left, right string) {
	if left := n.replacements[typ]; left != "" {
		if strings.ReplaceAll(instance, "_", "") == typ {
			instance = ""
		}
		return left, instance
	}
	service, rest, _ := strings.Cut(typ, "_")
	replaced, ok := n.replacements[service]
	if !ok {
		replaced = service
	}
	left = replaced
	if rest = strings.ReplaceAll(rest, "_", " "); rest != "" {
		left = strings.TrimSpace(replaced + " " + rest)
	}
	squashed := strings.ToLower(strings.ReplaceAll(instance, "_", ""))
	if squashed == strings.ToLower(service) || squashed == strings.ToLower(strings.ReplaceAll(replaced, " ", "")) {
		instance = ""
	}
	return left, instance
}
