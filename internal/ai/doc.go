// Package ai asks a language model for suggestions: a title, labels for arrows
// that are there, people and networks outside the cloud, and numbered flows.
//
// The model never edits the graph. Its reply is read into a [Suggestion], which
// has no place for removing, disconnecting or changing anything, and is checked
// against the graph each time before it is applied, also when it comes from a
// saved file. [Annotate] does all of it; [NewPrompt] and [Backend] with its
// Preview show beforehand what would be sent, and where.
//
// The prompt and the backends are a port of llm.py of TerraVision 0.60. What
// differs is in docs/workflows/ai/suggestions.md.
//
// Allowed imports from this module: graph, enrich, enrich/steps/annot, icons,
// rules, overlay, overlay/redact.
package ai
