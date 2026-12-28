package html

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// computed stands for a value that the plan does not know yet.
const computed = "Computed (known after apply)"

// switches are attributes for which true is a value even if there is no plan
// to tell: the list of _clean_metadata_dict.
func switches() []string {
	return []string{
		"_synthetic", "_data_source", "force_destroy", "get_password_data", "source_dest_check", "associate_public_ip_address",
		"user_data_replace_on_change", "enable_dns_support", "enable_dns_hostnames", "map_public_ip_on_launch",
	}
}

// present makes attributes fit for people, as _clean_metadata_dict does. It
// comes after redaction.
//
// Upstream bug, fixed: true is the marker for "known after apply", and the
// reference shows every true that is not in its short list that way, such as
// enabled = true. If the plan is known, it says which ones are unknown.
func (r Renderer) present(attrs *graph.Dict, marks []overlay.Marks, known bool) *graph.Dict {
	out := &graph.Dict{}
	for key, v := range attrs.All() {
		if strings.HasPrefix(key, "_") {
			continue
		}
		if v == graph.Bool(true) {
			unknown := !known && !slices.Contains(switches(), key)
			for _, m := range marks {
				if u, ok := m.Unknown.(*graph.Dict); ok && graph.Truthy(u.Get(key)) {
					unknown = true
				}
			}
			if unknown {
				v = graph.Str(computed)
			}
		}
		if s, ok := v.(graph.Str); ok && r.Redactor.Show && strings.HasPrefix(key, "user_data") && len(s) > 16 {
			if text, ok := redact.Decode(string(s)); ok {
				out.Set(key, graph.Str(text))
				continue
			}
		}
		out.Set(key, tidy(v))
	}
	return out
}

// tidy is _normalize_value: containers written as text become containers, and
// expressions lose their wrapping.
func tidy(v graph.Value) graph.Value {
	s, ok := v.(graph.Str)
	if !ok {
		return v
	}
	text := strings.TrimSpace(string(s))
	if len(text) > 1 && (text[0] == '[' && text[len(text)-1] == ']' || text[0] == '{' && text[len(text)-1] == '}') {
		parsed, _, err := graph.LiteralEval(text)
		if err != nil {
			parsed, err = graph.DecodeJSON([]byte(text))
		}
		switch parsed.(type) {
		case *graph.Dict, *graph.List, *graph.Set:
			if err == nil {
				return tidyAll(parsed)
			}
		}
	}
	return graph.Str(cleanText(text))
}

func tidyAll(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		out := &graph.Dict{}
		for key, x := range v.All() {
			out.Set(key, tidyAll(x))
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for _, x := range v.Items {
			out.Append(tidyAll(x))
		}
		return out
	case graph.Str:
		return graph.Str(cleanText(string(v)))
	}
	return v
}

var expression = regexp.MustCompile(`\$\{([^}]+)\}`)

// cleanText is _clean_string_value.
func cleanText(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "${") {
		s = expression.ReplaceAllString(graph.RemoveTerraformFunctions(s), "$1")
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' && !strings.Contains(s[1:len(s)-1], `"`) {
		s = s[1 : len(s)-1]
	}
	return strings.TrimSpace(strings.ReplaceAll(s, `"UNKNOWN"`, "<unknown>"))
}

// encode writes a value as JSON.
func encode(v graph.Value) json.RawMessage {
	return graph.EncodeJSON(plain(v), graph.JSONFormat{Compact: true, Unicode: true, SortKeys: true})
}

// plain replaces what JSON does not have: sets and numbers that are not finite.
func plain(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		out := &graph.Dict{}
		for key, x := range v.All() {
			out.Set(key, plain(x))
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for _, x := range v.Items {
			out.Append(plain(x))
		}
		return out
	case *graph.Set:
		var items []graph.Value
		for _, x := range v.Items() {
			items = append(items, plain(x))
		}
		slices.SortFunc(items, func(a, b graph.Value) int { return strings.Compare(graph.PyRepr(a), graph.PyRepr(b)) })
		return graph.NewList(items...)
	case graph.Float:
		if math.IsInf(float64(v), 0) || math.IsNaN(float64(v)) {
			return graph.Str(graph.PyStr(v))
		}
	case graph.Str:
		return graph.Str(strings.ToValidUTF8(string(v), "\ufffd"))
	}
	return v
}
