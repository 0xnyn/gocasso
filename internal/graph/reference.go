package graph

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file finds and compares addresses exactly. It is what the corrections of
// the reference's text matching use in place of the helpers in names.go.

// Reference is an address that a text refers to, such as the aws_subnet.a[0] of
// "${module.net.aws_subnet.a[0].id}".
type Reference struct {
	Address
	// Any is set if an index is there but its value is not: [*], [count.index],
	// [each.key] or another expression.
	Any bool
}

// resourcePrefixes start the types that a reference can be to: those of the
// supported clouds.
func resourcePrefixes() []string {
	return []string{"aws_", "azurerm_", "azuread_", "azapi_", "google_"}
}

func isNameRune(r rune) bool {
	return r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r) ||
		unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r)
}

// References returns the resources that a text refers to, in order, each once.
// Unlike [ExtractTerraformResource] it reads whole names, hyphens included,
// with their module path and index, and none that starts within a longer word.
func References(text string) []Reference {
	var found []Reference
	seen := map[string]bool{}
	for at := 0; at < len(text); {
		r, size := utf8.DecodeRuneInString(text[at:])
		if !isNameRune(r) {
			at += size
			continue
		}
		if at > 0 && text[at-1] == '.' { // the middle of some other path
			at += len(leadingName(text[at:]))
			continue
		}
		ref, n := parseReference(text[at:])
		if n == 0 {
			at += len(leadingName(text[at:]))
			continue
		}
		key := ref.String()
		if ref.Any {
			key += "[*]"
		}
		if !seen[key] {
			seen[key] = true
			found = append(found, ref)
		}
		at += n
	}
	return found
}

func leadingName(s string) string {
	if i := strings.IndexFunc(s, func(r rune) bool { return !isNameRune(r) }); i >= 0 {
		return s[:i]
	}
	return s
}

// parseReference reads a reference at the start of s and returns its length, or
// 0 if there is none.
func parseReference(s string) (Reference, int) {
	var ref Reference
	rest := s
	name := func() string {
		n := leadingName(rest)
		rest = rest[len(n):]
		return n
	}
	for strings.HasPrefix(rest, "module.") {
		rest = rest[len("module."):]
		step := ModuleStep{Name: name()}
		step.Key, _, rest = parseIndex(rest)
		if step.Name == "" || !strings.HasPrefix(rest, ".") {
			return ref, 0
		}
		rest = rest[1:]
		ref.Module = append(ref.Module, step)
	}
	if after, ok := strings.CutPrefix(rest, "data."); ok {
		ref.Mode, rest = Data, after
	}
	ref.Type = name()
	known := false
	for _, p := range resourcePrefixes() {
		known = known || strings.HasPrefix(ref.Type, p) && len(ref.Type) > len(p)
	}
	if !known || !strings.HasPrefix(rest, ".") {
		return ref, 0
	}
	rest = rest[1:]
	if ref.Name = name(); ref.Name == "" {
		return ref, 0
	}
	ref.Key, ref.Any, rest = parseIndex(rest)
	if !ref.Any && ref.Key.Kind == NoKey && strings.HasPrefix(rest, ".*") {
		ref.Any = true
	}
	return ref, len(s) - len(rest)
}

// parseIndex reads an index at the start of s and returns what follows it. any
// is set for one that is not a number or a text.
func parseIndex(s string) (key InstanceKey, anyKey bool, rest string) {
	if !strings.HasPrefix(s, "[") {
		return key, false, s
	}
	p := addressParser{in: s}
	if k, reason := p.key(); reason == "" && k.Kind != BareKey {
		return k, false, s[p.pos:]
	}
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '[':
			depth++
		case ']':
			if depth--; depth == 0 {
				return key, true, s[i+1:]
			}
		}
	}
	return key, true, ""
}

// SameResource reports whether link is target or, if target is a resource
// without index, one of its instances or copies; if target is an instance, one
// of its copies. Both must be in the same module instance.
//
// It is the exact form of the test in [ListOfParents], which takes any link
// that starts like the target. A name that is no address only equals itself.
func SameResource(link, target string) bool {
	if link == target {
		return true
	}
	t, err := ParseAddress(target)
	if err != nil {
		return false
	}
	l, err := ParseAddress(link)
	if err != nil || t.Copy != 0 || l.Type != t.Type || l.Name != t.Name || l.Mode != t.Mode ||
		l.ModulePath() != t.ModulePath() {
		return false
	}
	return t.Key.Kind == NoKey || l.Key == t.Key && l.Echo == t.Echo
}

// Parents returns the nodes with a link to target, or to an instance or copy of
// it; see [SameResource]. A target that ends in ".*" stands for a type.
func Parents(g *Graph, target string) []string {
	kind, isType := strings.CutSuffix(target, ".*")
	var parents []string
	for node, links := range g.All() {
		for _, link := range links.All() {
			if isType && TypeOf(link) == kind || !isType && SameResource(link, target) {
				parents = append(parents, node)
				break
			}
		}
	}
	return parents
}

// IsSubnet reports whether a node is a subnet, of any provider.
func IsSubnet(node string) bool {
	switch TypeOf(node) {
	case "aws_subnet", "azurerm_subnet", "google_compute_subnetwork":
		return true
	}
	return false
}

// familyPatterns are the type patterns of the reference's rules that stand for
// all types that start with them; so do those that end in "_". Any other
// pattern is one whole type.
func familyPatterns() []string {
	return []string{
		"aws_cloudfront", "aws_eks", "aws_secretsmanager", "azurerm_monitor",
	}
}

// TypeMatches reports whether a type pattern of the reference's rules is about a
// resource type. The reference looks for the pattern anywhere in the type, or
// even in the whole address; this takes it for what its author meant:
//
//   - "aws_vpc" and "aws_vpc." are the type aws_vpc, and not aws_vpc_endpoint;
//   - "aws_", and a few others, are all types that start like that;
//   - "_virtual_machine." and "eks_node_group", which start with no provider,
//     are all types that end like that.
func TypeMatches(resourceType, pattern string) bool {
	pattern = strings.TrimSuffix(pattern, ".")
	switch {
	case pattern == "" || resourceType == pattern:
		return true
	case strings.HasSuffix(pattern, "_") || slices.Contains(familyPatterns(), pattern):
		return strings.HasPrefix(resourceType, pattern)
	case ProviderForResource(pattern) == Unknown && !strings.HasPrefix(pattern, "tv_"):
		return strings.HasSuffix(resourceType, pattern)
	}
	return false
}

// IsLike is [TypeMatches] for a node. A pattern with a name, type.name, is that
// resource.
func IsLike(node, pattern string) bool {
	if i := strings.Index(pattern, "."); i >= 0 && i < len(pattern)-1 {
		return SameResource(node, pattern)
	}
	return TypeMatches(TypeOf(node), pattern)
}

// CompareNames orders names as text, but runs of digits by their value:
// "x~2" comes before "x~10".
func CompareNames(a, b string) int {
	digits := func(s string) string { return s[:len(s)-len(strings.TrimLeft(s, "0123456789"))] }
	x, y := a, b
	for x != "" && y != "" {
		n, m := digits(x), digits(y)
		if n != "" && m != "" {
			p, q := strings.TrimLeft(n, "0"), strings.TrimLeft(m, "0")
			if c := cmp.Or(cmp.Compare(len(p), len(q)), strings.Compare(p, q)); c != 0 {
				return c
			}
			x, y = x[len(n):], y[len(m):]
			continue
		}
		if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		}
		x, y = x[1:], y[1:]
	}
	return cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(a, b))
}
