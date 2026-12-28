package mcpserver

import (
	"context"
	"crypto/sha256"
	_ "embed" // for the page
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// uiExtension is the identifier of MCP Apps.
	uiExtension = "io.modelcontextprotocol/ui"
	// uiMimeType is the only type that hosts accept for a view.
	uiMimeType = "text/html;profile=mcp-app"
)

//go:embed view/diagram.html
var viewPage string

// view is the page that chat apps show with a diagram. Hosts keep pages by
// address, even across restarts, so the address has a hash of the page and its
// policy.
type view struct {
	uri, html string
	meta      mcp.Meta
}

func newView(version string) (view, error) {
	html := strings.Replace(viewPage, "__VERSION__", version, 1)
	meta := mcp.Meta{"ui": map[string]any{
		// The page uses no network. MCP Inspector blocks even data: images unless
		// they are declared; other hosts allow them anyway.
		"csp":           map[string]any{"resourceDomains": []string{"data:"}},
		"permissions":   map[string]any{"clipboardWrite": map[string]any{}},
		"prefersBorder": true,
	}}
	policy, err := json.Marshal(meta) // keys are sorted
	if err != nil {
		return view{}, err
	}
	sum := sha256.Sum256(append(policy, html...))
	return view{uri: "ui://gocasso/diagram-" + hex.EncodeToString(sum[:6]) + ".html", html: html, meta: meta}, nil
}

func (v view) register(s *mcp.Server) {
	s.AddResource(&mcp.Resource{
		URI:         v.uri,
		Name:        "gocasso-diagram",
		Title:       "gocasso diagram",
		Description: "Shows a rendered cloud architecture diagram with zoom, and buttons to open, edit and copy it.",
		MIMEType:    uiMimeType,
		Size:        int64(len(v.html)),
		Meta:        v.meta,
	}, v.read)
	// After an update an old conversation may still ask for the previous address.
	s.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: "ui://gocasso/diagram-{hash}.html",
		Name:        "gocasso-diagram-any-version",
		Description: "The diagram view under an address from before an update.",
		MIMEType:    uiMimeType,
		Meta:        v.meta,
	}, v.read)
}

func (v view) read(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
		URI: req.Params.URI, MIMEType: uiMimeType, Text: v.html, Meta: v.meta,
	}}}, nil
}

// uiMeta is the _meta of a tool. An empty address means that it has no view.
func uiMeta(uri string, visibility ...string) mcp.Meta {
	ui := map[string]any{"visibility": visibility}
	m := mcp.Meta{"ui": ui}
	if uri != "" {
		ui["resourceUri"] = uri
		m["ui/resourceUri"] = uri // the old form, for older hosts
	}
	return m
}

// showsView reports whether the app that makes this call shows the view. In
// protocol 2026-07-28 the capabilities come with each request.
func showsView(c *mcp.ClientCapabilities) bool {
	if c == nil {
		return false
	}
	settings, _ := c.Extensions[uiExtension].(map[string]any)
	types, _ := settings["mimeTypes"].([]any)
	return slices.Contains(types, any(uiMimeType))
}
