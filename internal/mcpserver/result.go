package mcpserver

import (
	"bytes"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/0xnyn/gocasso/internal/engine"
)

// diagramResult is what render_graph and generate_diagram return. The view reads
// it too.
type diagramResult struct {
	Path     string   `json:"path"`
	Format   string   `json:"format"`
	Provider string   `json:"provider"`
	Title    string   `json:"title"`
	Files    files    `json:"files"`
	Warnings []string `json:"warnings,omitempty"`
	NextStep string   `json:"next_step"`
	// Corrections is not in the result of render_graph.
	Corrections *engine.CorrectionReport `json:"corrections,omitempty"`
	// GraphPath and the counts are only in the result of render_graph.
	GraphPath string `json:"graph_path,omitempty"`
	NodeCount *int   `json:"node_count,omitempty"`
	EdgeCount *int   `json:"edge_count,omitempty"`
	Display   string `json:"display"`
}

// files maps kinds of file to paths, in order.
type files []struct{ kind, path string }

func (f *files) add(kind, path string) {
	*f = append(*f, struct{ kind, path string }{kind, path})
}

func (f files) get(kind string) string {
	for _, e := range f {
		if e.kind == kind {
			return e.path
		}
	}
	return ""
}

// MarshalJSON writes an object with the files in order.
func (f files) MarshalJSON() ([]byte, error) {
	b := []byte{'{'}
	for i, e := range f {
		if i > 0 {
			b = append(b, ',')
		}
		for j, s := range []string{e.kind, e.path} {
			if j > 0 {
				b = append(b, ':')
			}
			quoted, err := json.Marshal(s)
			if err != nil {
				return nil, err
			}
			b = append(b, quoted...)
		}
	}
	return append(b, '}'), nil
}

// textOf is a result as JSON for the text block, the one part of a result that
// clients of every protocol version read.
func textOf(v any, indent string) (*mcp.TextContent, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false) // arrows are easier to read, and shorter
	e.SetIndent("", indent)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return &mcp.TextContent{Text: string(bytes.TrimSpace(b.Bytes()))}, nil
}
