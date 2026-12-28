package graph

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// This file ports the reference's helpers on node names one to one, quirks
// included (project/planning/13, ID-1). Each is tested against the Python original
// on every node name in the golden corpus. New code should use [Address].
//
// "Python raises" marks inputs for which the original has no result; what
// happens here instead is stated, and no golden case reaches it.

// AddressParts is _address_parts: name split on the dots that are neither in
// brackets nor in quotes.
//
// Quirks, kept: an escaped quote inside a key ends the quoting, and an
// unmatched "[" makes the rest one part.
func AddressParts(name string) []string {
	var parts []string
	start, depth, quoted := 0, 0, false
	for i := range len(name) {
		switch c := name[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[':
			depth++
		case c == ']':
			depth = max(0, depth-1)
		case c == '.' && depth == 0:
			parts = append(parts, name[start:i])
			start = i + 1
		}
	}
	return append(parts, name[start:])
}

// NoModuleName is get_no_module_name: the last two parts of the name if
// "module." occurs anywhere in it, else the name itself.
//
// Quirks, kept: "module." need not be at the start ("aws_x.my_module.y" gives
// "my_module.y"), and the "data." of a data source is dropped too, but only
// inside a module. Python returns None for "", and raises when all dots are
// inside a key; both return the name unchanged here.
func NoModuleName(name string) string {
	if !strings.Contains(name, "module.") {
		return name
	}
	// The last two of [AddressParts] are the end of the name. This is called for
	// every link of the graph over and over, so it must not allocate.
	start, last := -1, -1 // of the second to last part, and of the last
	depth, quoted := 0, false
	for i := range len(name) {
		switch c := name[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[':
			depth++
		case c == ']':
			depth = max(0, depth-1)
		case c == '.' && depth == 0:
			start, last = max(last, 0), i+1
		}
	}
	if last < 0 {
		return name
	}
	return name[start:]
}

// TypeOf is the idiom get_no_module_name(node).split(".")[0], which the
// reference uses for the resource type of a node.
func TypeOf(name string) string {
	kind, _, _ := strings.Cut(NoModuleName(name), ".")
	return kind
}

// NoModuleNoNumberName is get_no_module_no_number_name: like [NoModuleName],
// but also without index and copy number.
//
// Quirks, kept: here every dot separates, also one inside a key, so
// `module.a.aws_x.y["b.c"]` gives `y`; and the name is cut at the first "[",
// so a copy number goes only if an index precedes it.
func NoModuleNoNumberName(name string) string {
	if strings.Contains(name, "module.") {
		parts := strings.Split(name, ".")
		name = parts[len(parts)-2] + "." + parts[len(parts)-1]
	}
	name, _, _ = strings.Cut(name, "[")
	return name
}

// ModuleAddress is module_address: the module instance a node sits in, keys
// included, or "" at the top level.
func ModuleAddress(name string) string {
	parts := AddressParts(name)
	n := 0
	for len(parts)-n > 2 && parts[n] == "module" {
		n += 2
	}
	return strings.Join(parts[:n], ".")
}

// HasOwnIndex is has_own_index: whether the resource itself, not its module,
// has a count index or for_each key.
//
// Quirk, kept: the name is first cut at the first "~", also one inside a key.
func HasOwnIndex(name string) bool {
	parts := AddressParts(beforeCopy(name))
	return strings.Contains(parts[len(parts)-1], "[")
}

// WithoutOwnIndex is without_own_index: the name without the resource's own
// index and copy number; module keys stay. It has the quirk of [HasOwnIndex].
func WithoutOwnIndex(name string) string {
	parts := AddressParts(beforeCopy(name))
	last := len(parts) - 1
	parts[last], _, _ = strings.Cut(parts[last], "[")
	return strings.Join(parts, ".")
}

// beforeCopy is the idiom name.split("~")[0].
func beforeCopy(name string) string {
	name, _, _ = strings.Cut(name, "~")
	return name
}

// RemoveBracketsAndNumbers is remove_brackets_and_numbers: the name without
// anything in square brackets, module keys included.
//
// Quirks, kept: brackets do not nest and quotes mean nothing, so a "]" inside a
// key ends it early. Despite its name it leaves copy numbers alone.
func RemoveBracketsAndNumbers(name string) string {
	var b strings.Builder
	inside := false
	for _, r := range name {
		switch {
		case r == '[':
			inside = true
		case r == ']':
			inside = false
		case !inside:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var countIndex = regexp.MustCompile(`\[` + pyDigit + `+\]`)

// RemoveNumberedSuffix is remove_numbered_suffix: the name up to the first "~",
// without any count index, module indexes included. for_each keys stay.
//
// It is also _base_resource of graphmaker.py, which is the same function.
func RemoveNumberedSuffix(name string) string {
	return countIndex.ReplaceAllLiteralString(beforeCopy(name), "")
}

var trailingIndexes = regexp.MustCompile(`(?:\[[^\]]*\])+` + pyEnd)

// BaseAddress is _base_address of tfwrapper.py: the name up to the first "~",
// without the indexes at its end. Module keys stay.
//
// Quirk, kept: a key that contains "]" is only cut from that point on.
func BaseAddress(name string) string {
	return trailingIndexes.ReplaceAllString(beforeCopy(name), "$1")
}

var copySuffix = regexp.MustCompile(`~` + pyDigit + `+` + pyEnd)

// InstanceBase is _instance_base of graphmaker.py: the name without anything in
// brackets, module keys included, and without copy number.
//
// It is also _normalize_for_gvid_match of tfwrapper.py.
func InstanceBase(name string) string {
	return copySuffix.ReplaceAllString(RemoveBracketsAndNumbers(name), "$1")
}

var quotedKey = regexp.MustCompile(`\["([^"]*)"\]`)

// ForeachKey is _foreach_key of graphmaker.py: the last quoted key in the name.
//
// Quirks, kept: that may be the module's key when the resource has none, and a
// key with an escaped quote is not found.
func ForeachKey(name string) (string, bool) {
	keys := quotedKey.FindAllStringSubmatch(name, -1)
	if len(keys) == 0 {
		return "", false
	}
	return keys[len(keys)-1][1], true
}

// InstanceCount is _instance_count of graphmaker.py: how many indexed instances
// of resource, a name without module path, the graph has in all modules
// together.
func InstanceCount(resource string, g *Graph) int {
	instances := map[string]bool{}
	for node := range g.All() {
		if strings.HasPrefix(NoModuleName(node), resource+"[") {
			instances[beforeCopy(node)] = true
		}
	}
	return len(instances)
}

// InnermostModuleName is _innermost_module_name: the name after the last
// "module", its key included, or "". Quirk, kept: dots inside keys separate.
func InnermostModuleName(name string) string {
	if !strings.Contains(name, "module.") {
		return ""
	}
	parts := strings.Split(name, ".")
	for i := len(parts) - 2; i >= 0; i-- {
		if parts[i] == "module" {
			return parts[i+1]
		}
	}
	return ""
}

var hclName = regexp.MustCompile(`^([^\[]*?)(\[.*\])?(~` + pyDigit + `+)?\n?\z`)

// HCLResourceName is _hcl_resource_name: the resource's label with its key and
// copy number. Quirk, kept: with a module key, everything from that key on is
// taken for the resource's.
func HCLResourceName(name string) string {
	m := hclName.FindStringSubmatch(name)
	if m == nil {
		return name
	}
	return m[1][strings.LastIndex(m[1], ".")+1:] + m[2] + m[3]
}

var firstQuotedKey = regexp.MustCompile(`\["([^"]+)"\]`)

// ForeachKeyWords is _foreach_key_words: the first quoted key in the name, its
// words separated by spaces, or "". Quirk, kept: the first may be a module's.
func ForeachKeyWords(name string) string {
	m := firstQuotedKey.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	words := strings.FieldsFunc(m[1], func(r rune) bool { return strings.ContainsRune("._-/", r) })
	return strings.Join(words, " ")
}

// CheckListForDash is check_list_for_dash: whether every name has a "~".
// Quirks, kept: true for an empty list, and a "~" inside a key counts.
func CheckListForDash(names []string) bool {
	return !slices.ContainsFunc(names, func(n string) bool { return !strings.Contains(n, "~") })
}

// UniqueServices is unique_services: the sorted distinct first parts of the
// names. Quirk, kept: for a node in a module that part is "module".
func UniqueServices(names []string) []string {
	services := map[string]bool{}
	for _, name := range names {
		first, _, _ := strings.Cut(name, ".")
		services[PyStrip(first)] = true
	}
	return slices.Sorted(maps.Keys(services))
}

// FindResourceContaining is find_resource_containing: the first name with
// keyword anywhere in it.
func FindResourceContaining(names []string, keyword string) (string, bool) {
	i := slices.IndexFunc(names, func(n string) bool { return strings.Contains(n, keyword) })
	if i < 0 {
		return "", false
	}
	return names[i], true
}

// FindAllResourcesContaining is find_all_resources_containing: the names with
// keyword anywhere in them. Where Python returns False this returns nil.
func FindAllResourcesContaining(names []string, keyword string) []string {
	var found []string
	for _, n := range names {
		if strings.Contains(n, keyword) {
			found = append(found, n)
		}
	}
	return found
}

// RemoveAllItems is remove_all_items: a copy of names without item.
func RemoveAllItems(names []string, item string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == item })
}

var terraformReferences = []*regexp.Regexp{ //nolint:gochecknoglobals // compiled patterns, never written
	regexp.MustCompile(`aws_` + pyWord + `+\.` + pyWord + `+`),
	regexp.MustCompile(`(?:azurerm|azuread|azapi)_` + pyWord + `+\.` + pyWord + `+`),
	regexp.MustCompile(`google_` + pyWord + `+\.` + pyWord + `+`),
}

var moduleReference = regexp.MustCompile(
	`module\.(` + pyWord + `+)\.(` + pyWord + `+_` + pyWord + `+)\.(` + pyWord + `+)`)

// ExtractTerraformResource is extract_terraform_resource: the resource
// references in a text, all of AWS first, then Azure, GCP, and those in
// modules.
//
// Quirks, kept: names end at a hyphen ("aws_x.my-app" gives "aws_x.my"); a
// prefix is found inside longer words; a reference inside a module is listed
// twice, once without its module; module keys and nested modules are not
// understood; data sources lose their "data.".
func ExtractTerraformResource(text string) []string {
	var found []string
	for _, pattern := range terraformReferences {
		found = append(found, pattern.FindAllString(text, -1)...)
	}
	// The original's pattern goes on to swallow an optional "[*]" and ".id".
	// Neither can hold the start of another match, so they are left out.
	return append(found, moduleReference.FindAllString(text, -1)...)
}

var interpolation = regexp.MustCompile(`\$\{([^}]+)\}`)

// functionCalls match the reference's list of functions, in its order. The
// first that occurs in an expression wins, wherever it stands.
var functionCalls = func() []*regexp.Regexp { //nolint:gochecknoglobals // compiled patterns, never written
	var calls []*regexp.Regexp
	for _, name := range []string{
		"try", "coalesce", "lookup", "element", "length", "join", "split", "format", "formatlist",
	} {
		calls = append(calls, regexp.MustCompile(
			name+pySpace+`*\(`+pySpace+`*([^,)]+)(?:`+pySpace+`*,`+pySpace+`*[^)]+)?`+pySpace+`*\)`))
	}
	return calls
}()

// RemoveTerraformFunctions is remove_terraform_functions: each ${...} replaced
// by the first argument of a well-known function called in it, or else by its
// content.
//
// Quirks, kept: whatever else the expression holds is lost, a name that merely
// ends in a function's name counts as a call of it, and expressions with braces
// inside are cut at the first "}".
func RemoveTerraformFunctions(text string) string {
	return interpolation.ReplaceAllStringFunc(text, func(expression string) string {
		content := expression[2 : len(expression)-1]
		for _, call := range functionCalls {
			if m := call.FindStringSubmatch(content); m != nil {
				return m[1]
			}
		}
		return content
	})
}

// CheckForDomain is check_for_domain: whether a common domain ending occurs
// anywhere in s, unless s starts with a dot.
func CheckForDomain(s string) bool {
	if strings.HasPrefix(s, ".") {
		return false
	}
	return slices.ContainsFunc([]string{".com", ".net", ".org", ".io", ".biz"},
		func(end string) bool { return strings.Contains(s, end) })
}

// CleanupCurlies is cleanup_curlies: s without "$", "{" and "}", stripped.
func CleanupCurlies(s string) string {
	return PyStrip(strings.NewReplacer("$", "", "{", "", "}", "").Replace(s))
}

// Cleanup is cleanup: s with punctuation turned into spaces, stripped.
//
// Quirk, kept: double spaces are halved after most characters were replaced but
// before "," and "[" are, and only once.
func Cleanup(s string) string {
	for _, old := range []string{"\\", "`", "*", "{", "}", "(", ")", ">", "!", "$", "'", `"`, "  ", ",", "["} {
		s = strings.ReplaceAll(s, old, " ")
	}
	return PyStrip(s)
}

// StripVarCurlies is strip_var_curlies: s with each "${...}" replaced by its
// content and a space; other braces stay.
//
// Quirks, kept: ".id}" loses its ".id" everywhere, and every "~" in s is
// dropped and taken for the start of an expression.
func StripVarCurlies(s string) string {
	s = strings.ReplaceAll(s, ".id}", "}")
	s = strings.ReplaceAll(s, "${", "~")
	var b strings.Builder
	var open []rune
	for _, r := range s {
		switch {
		case r == '~':
			open = append(open, r)
			continue
		case r == '{':
			open = append(open, r)
		case r == '}' && len(open) > 0:
			top := open[len(open)-1]
			open = open[:len(open)-1]
			if top == '~' {
				r = ' '
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// FindNth is find_nth: the position, in characters, of the nth occurrence of
// sub in s, counting from 1, or -1. Quirk, kept: after a miss the search starts
// over, so asking for the third of one occurrence finds the first again.
//
// Python recurses without end for n < 1; here that is n = 1.
func FindNth(s, sub string, n int) int { return findNth([]rune(s), []rune(sub), n) }

func findNth(s, sub []rune, n int) int {
	at := runeIndex(s, sub, 0)
	for ; n > 1; n-- {
		at = runeIndex(s, sub, at+1)
	}
	return at
}

// runeIndex is s.find(sub, from).
func runeIndex(s, sub []rune, from int) int {
	for i := from; i+len(sub) <= len(s); i++ {
		if slices.Equal(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// FindBetween is find_between without its replace option: the text after the
// first begin, up to end.
//
// Quirks, kept: for end ")", nested parentheses are only counted up to the
// first ")", and the end is then that many ")" from the start of the *text*;
// for end " ", if the result does not end in a space (it never does), it is cut
// at the first character that is not a letter, "_" or "~". A missing end means
// the rest of the text, but for ")" all except the last character.
//
// The original's occurrence parameter has no effect and is left out. Python
// raises for an empty end, and for an empty begin unless end is ")"; here the
// result is "".
func FindBetween(text, begin, end string) string {
	if end == ")" && strings.Contains(text, begin) {
		return findCall(text, begin)
	}
	_, rest, found := strings.Cut(text, begin)
	if !found || begin == "" || end == "" {
		return ""
	}
	middle, _, _ := strings.Cut(rest, end)
	if end == " " {
		i := strings.IndexFunc(middle, func(r rune) bool {
			return !unicode.IsLetter(r) && r != '_' && r != '~'
		})
		if i >= 0 {
			middle = middle[:i]
		}
	}
	return middle
}

func findCall(text, begin string) string {
	runes, closing := []rune(text), []rune(")")
	start := runeIndex(runes, []rune(begin), 0)
	from := start + len([]rune(begin))
	middle := pySlice(runes, from, runeIndex(runes, closing, start))
	if nested := strings.Count(middle, "("); nested > 0 {
		middle = pySlice(runes, from, findNth(runes, closing, nested+1))
	}
	return middle
}

// pySlice is s[from:to], where a negative to counts from the end.
func pySlice(s []rune, from, to int) string {
	if to < 0 {
		to += len(s)
	}
	if from >= to || from >= len(s) {
		return ""
	}
	return string(s[from:to])
}
