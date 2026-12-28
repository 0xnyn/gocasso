package graph

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Provider is a cloud provider, by the reference's name for it.
type Provider string

// The providers the reference knows.
const (
	AWS     Provider = "aws"
	Azure   Provider = "azure"
	GCP     Provider = "gcp"
	Unknown Provider = "unknown"
)

// ErrNoProvider means that no resource belongs to a supported provider.
var ErrNoProvider = errors.New("could not detect a supported cloud provider: " +
	"no aws_, azurerm_ or google_ resources found")

type prefixRule struct {
	prefix   string
	provider Provider
}

// providerPrefixes is PROVIDER_PREFIXES of provider_detector.py.
func providerPrefixes() []prefixRule {
	return []prefixRule{
		{"aws_", AWS},
		{"azurerm_", Azure},
		{"azuread_", Azure},
		{"azurestack_", Azure},
		{"azapi_", Azure},
		{"google_", GCP},
	}
}

// pseudoPrefixes is TV_PROVIDER_PREFIXES of provider_detector.py.
func pseudoPrefixes() []prefixRule {
	return []prefixRule{
		{"tv_aws_", AWS},
		{"tv_azurerm_", Azure},
		{"tv_azure_", Azure},
		{"tv_gcp_", GCP},
	}
}

func matchPrefix(s string, rules []prefixRule) Provider {
	for _, r := range rules {
		if strings.HasPrefix(s, r.prefix) {
			return r.provider
		}
	}
	return Unknown
}

// ProviderForResource is get_provider_for_resource.
//
// Quirks, kept: every dot-separated part is looked at, so a node *named* like a
// type counts ("tv_gcp_users_icon.aws_team" is AWS), and tv_ types are not
// recognised.
func ProviderForResource(name string) Provider {
	for part := range strings.SplitSeq(name, ".") {
		if p := matchPrefix(part, providerPrefixes()); p != Unknown {
			return p
		}
	}
	return Unknown
}

var modulePath = regexp.MustCompile(`^(?:module\.[A-Za-z0-9_-]+(?:\[[^\]]+\])?\.)+`)

// ProviderForNode is get_graph_node_provider: the provider of a node in a graph
// file, by its type alone, tv_ types included.
//
// Quirk, kept: a module key that contains "]" hides the type.
func ProviderForNode(name string) Provider {
	kind, _, _ := strings.Cut(modulePath.ReplaceAllLiteralString(name, ""), ".")
	if p := matchPrefix(kind, pseudoPrefixes()); p != Unknown {
		return p
	}
	return matchPrefix(kind, providerPrefixes())
}

// ProviderForType returns the provider of the type in an address. What the node or
// its keys are called does not matter.
func ProviderForType(address string) Provider {
	kind := TypeOf(address)
	if a, err := ParseAddress(address); err == nil {
		kind = a.Type
	}
	if p := matchPrefix(kind, pseudoPrefixes()); p != Unknown {
		return p
	}
	return matchPrefix(kind, providerPrefixes())
}

// providerCounts counts names per provider, in the order first met.
func providerCounts(names []string) *Map[int] {
	counts := &Map[int]{}
	for _, name := range names {
		p := string(ProviderForResource(name))
		counts.Set(p, counts.Get(p)+1)
	}
	return counts
}

// primary is Python's max(counts, key=counts.get) over the known providers: the
// first of those with the highest count.
func primary(counts *Map[int]) Provider {
	best, most := Unknown, 0
	for p, n := range counts.All() {
		if Provider(p) != Unknown && n > most {
			best, most = Provider(p), n
		}
	}
	return best
}

// ProviderOfGraph is get_primary_provider_or_default for a graph file: the
// provider of most nodes. It counts with [ProviderForResource], so a graph of
// nothing but tv_ types has none and returns [ErrNoProvider], as upstream.
func ProviderOfGraph(g *Graph) (Provider, error) {
	p := primary(providerCounts(g.Keys()))
	if p == Unknown {
		return p, ErrNoProvider
	}
	return p, nil
}

// DetectProviders is detect_providers. Its input is all_resource, the parsed
// resource blocks by file, and its result the provider_detection dict.
//
// Quirk, kept: the confidence compares the number of resources of no known
// provider with the number of *files*, so it says little.
func DetectProviders(allResource *Dict) (*Dict, error) {
	var types []string
	for _, blocks := range allResource.All() {
		l, ok := blocks.(*List)
		if !ok {
			continue
		}
		for _, block := range l.Items {
			switch block := block.(type) {
			case *Dict:
				types = append(types, block.Keys()...)
			case Str:
				types = append(types, string(block))
			}
		}
	}
	counts := providerCounts(types)
	best := primary(counts)
	if best == Unknown {
		return nil, ErrNoProvider
	}
	known, perProvider := []string{}, &Dict{}
	for p, n := range counts.All() {
		if Provider(p) != Unknown {
			known = append(known, p)
			perProvider.Set(p, Int(n))
		}
	}
	slices.Sort(known)
	result := &Dict{}
	result.Set("providers", NewStrList(known...))
	result.Set("primary_provider", Str(best))
	result.Set("resource_counts", perProvider)
	result.Set("detection_method", Str("resource_prefix"))
	result.Set("confidence", Float(confidence(allResource.Len(), counts.Get(string(Unknown)))))
	return result, nil
}

// confidence is _calculate_confidence.
func confidence(total, unknown int) float64 {
	if total == 0 {
		return 0.3
	}
	ratio := float64(total-unknown) / float64(total)
	switch {
	case ratio >= 1:
		return 1
	case ratio >= 0.9:
		return 0.95
	case ratio >= 0.8:
		return 0.85
	case ratio >= 0.7:
		return 0.75
	case ratio >= 0.5:
		return 0.65
	default:
		return 0.4
	}
}
