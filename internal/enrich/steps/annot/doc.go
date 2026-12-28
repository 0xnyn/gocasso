// Package annot ports the reference's annotations.py and agentcore_project.py:
// enrichment step 6 (inject_agentcore_project), step 8 (add_annotations), and
// what the later stages, the CLI and the MCP server need of annotation files:
// merging, checking, flow badges, and labels and attributes for graph files.
//
// Where the reference prints a warning, the functions here report it through a
// [Warn] or [enrich.Env.Warnf], without the leading "WARNING: ". What it prints
// for progress only ("+ node", "a --> b", "Added 3 AgentCore part(s)") is left
// out. Where it raises a TerravisionError they return an [*InvalidError] with
// the same text; where it would crash with a Python exception, another error.
package annot
