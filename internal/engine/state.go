package engine

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// State is a compiled input. It has a name here for callers that only pass it on.
type State = enrich.State

// ExportGraph returns a finished state as a graph file (.tvg.json), without a
// newline at the end. With services it is only the sorted list of resource types.
func ExportGraph(st *enrich.State, services bool) ([]byte, error) {
	// Upstream quirk (KW-206): the list has the names from inside the program, such
	// as aws_fargate, and not those of the exported graph.
	if services && !st.Corrects(enrich.KW206) {
		return graph.ServicesJSON(enrich.Exported(st)), nil
	}
	p, err := providerOf(st)
	if err != nil {
		return nil, err
	}
	if services {
		return graph.ServicesJSON(graph.Export(enrich.Exported(st), graph.Provider(p.Name))), nil
	}
	return graph.ExportJSON(enrich.Exported(st), graph.Provider(p.Name)), nil
}

// OutputName is the name for the files of a diagram, without extension. As in the
// reference, that of a diagram of Terraform code ends in the provider:
// architecture-aws.
func OutputName(name string, kind Kind, st *enrich.State) string {
	suffix := "-" + st.Provider()
	if kind == KindGraph || suffix == "-" || strings.HasSuffix(name, suffix) {
		return name
	}
	return name + suffix
}

// simplifyTipOver is SIMPLIFY_TIP_OVER.
const simplifyTipOver = 60

// SimplifyTip is simplify_tip: advice to use --simplified for a diagram that is
// too big to read, or "".
func SimplifyTip(st *enrich.State) string {
	p, err := providerOf(st)
	if err != nil {
		return ""
	}
	hidden := st.HiddenTypes()
	if len(hidden) == 0 {
		hidden = p.Tables.HideNodes
	}
	drawn := map[string]bool{}
	count := func(node string) {
		kind, _, _ := strings.Cut(graph.NoModuleName(node), ".")
		if !slices.Contains(p.Tables.GroupNodes, kind) && !slices.Contains(hidden, kind) {
			drawn[node] = true
		}
	}
	for node, targets := range st.Graph.All() {
		count(node)
		for _, target := range targets.All() {
			count(target)
		}
	}
	if len(drawn) <= simplifyTipOver {
		return ""
	}
	return fmt.Sprintf("This diagram draws %d resources. For an overview that leaves out networking and IAM detail, "+
		"draw it again with --simplified.", len(drawn))
}

// SourceLabel is the source as the footer shows it: without the password that a
// URL may have.
func SourceLabel(source string) string {
	forced, address, ok := strings.Cut(source, "::")
	if !ok {
		forced, address = "", source
	}
	u, err := url.Parse(address)
	if err != nil || u.User == nil || u.Host == "" {
		return source
	}
	if _, secret := u.User.Password(); !secret && u.Scheme == "ssh" {
		return source // git@
	}
	u.User = nil
	if ok {
		return forced + "::" + u.String()
	}
	return u.String()
}
