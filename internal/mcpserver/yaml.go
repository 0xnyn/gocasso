package mcpserver

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// encodeYAML writes a value as YAML that gocasso and TerraVision both read. It
// covers what an annotation file holds: mappings, lists and plain values.
func encodeYAML(v *graph.Dict) []byte {
	var b strings.Builder
	yamlDict(&b, v, "")
	return []byte(b.String())
}

func yamlDict(b *strings.Builder, d *graph.Dict, indent string) {
	first := true
	for key, v := range d.All() {
		if !first {
			b.WriteString(indent)
		}
		first = false
		b.WriteString(yamlString(key) + ":")
		switch v := v.(type) {
		case *graph.Dict:
			if v.Len() > 0 {
				b.WriteString("\n" + indent + "  ")
				yamlDict(b, v, indent+"  ")
				continue
			}
		case *graph.List:
			if len(v.Items) > 0 {
				b.WriteString("\n")
				yamlList(b, v, indent)
				continue
			}
		}
		b.WriteString(" " + yamlScalar(v) + "\n")
	}
}

func yamlList(b *strings.Builder, l *graph.List, indent string) {
	for _, item := range l.Items {
		b.WriteString(indent + "- ")
		if d, ok := item.(*graph.Dict); ok && d.Len() > 0 {
			yamlDict(b, d, indent+"  ")
			continue
		}
		b.WriteString(yamlScalar(item) + "\n")
	}
}

// yamlScalar writes anything else on one line. JSON is YAML too.
func yamlScalar(v graph.Value) string {
	if s, ok := v.(graph.Str); ok {
		return yamlString(string(s))
	}
	return string(graph.EncodeJSON(v, graph.JSONFormat{Unicode: true}))
}

// plainYAML matches texts that need no quotes: no reading of YAML takes them for
// a number, a date, a comment or a nested value.
var (
	plainYAML = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_./~()+-]*( (->|[A-Za-z0-9(][A-Za-z0-9_./~()+,-]*))*$`)
	wordYAML  = regexp.MustCompile(`(?i)^(y|n|yes|no|on|off|true|false|null)$`)
)

func yamlString(s string) string {
	if plainYAML.MatchString(s) && !wordYAML.MatchString(s) {
		return s
	}
	var b strings.Builder
	for _, r := range string(graph.EncodeJSON(graph.Str(s), graph.JSONFormat{Unicode: true})) {
		// Fine in JSON, but in YAML these end a line or are not allowed.
		if r >= 0x7f && r <= 0x9f || r == 0x2028 || r == 0x2029 || r == 0xfeff {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
