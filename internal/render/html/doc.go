// Package html writes the interactive page: one file with the diagram as SVG,
// the details of each resource, the facts of overlays, and the script that
// shows them. It needs nothing from the network. Sensitive values are taken out
// before they reach the page, unless the redactor is told to show them.
//
// The files in assets are a port of TerraVision's modules/templates/interactive.html,
// and D3; see CREDITS.md.
//
// Allowed imports from this module: render, render/svg, scene, scene/mark, style,
// layout, graph, enrich, overlay, overlay/redact.
package html
