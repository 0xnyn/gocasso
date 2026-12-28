// Package build makes a scene from a finished graph.
//
// What is drawn, in which box, and with which lines follows the reference's
// drawing.py, which is ported here in two parts: plan.go decides (which nodes
// and boxes exist, what contains what, which arrows are drawn and how), and
// build.go turns the plan into boxes with sizes. The plan is tested against
// the reference's own drawings of every golden case and graph file.
//
// Allowed imports from this module: enrich, enrich/steps/annot, graph, icons,
// rules, rules/model, scene, scene/label, scene/text, style.
package build
