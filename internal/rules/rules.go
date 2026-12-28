package rules

import (
	"fmt"
	"strings"

	"github.com/0xnyn/gocasso/internal/rules/aws"
	"github.com/0xnyn/gocasso/internal/rules/azure"
	"github.com/0xnyn/gocasso/internal/rules/gcp"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// The types of the tables. Package model has the ones not listed here: the
// element types of single tables.
type (
	// Provider is everything configured for one cloud provider.
	Provider = model.Provider
	// Tables holds a provider's constants.
	Tables = model.Tables
	// HandlerConfig is one resource handler entry.
	HandlerConfig = model.HandlerConfig
	// Transformation is one step of a handler entry.
	Transformation = model.Transformation
	// Transformer describes the parameters of one generic operation.
	Transformer = model.Transformer
	// Value is an argument of a transformation.
	Value = model.Value
)

// Names returns the providers that have rules.
func Names() []string { return []string{"aws", "azure", "gcp"} }

// Lookup returns a new copy of a provider's rules. The name is not case
// sensitive. Call it once and keep the result.
func Lookup(provider string) (*Provider, error) {
	switch strings.ToLower(provider) {
	case "aws":
		return aws.Provider(), nil
	case "azure":
		return azure.Provider(), nil
	case "gcp":
		return gcp.Provider(), nil
	}
	return nil, fmt.Errorf("provider %q is not supported; must be one of %s", provider, strings.Join(Names(), ", "))
}

// Common returns a new copy of the data that providers share. Call it once and
// keep the result.
func Common() *model.Common { return common() }

// Transformers returns the generic operations a handler entry can use, with
// their parameters.
func Transformers() []Transformer { return common().Transformers }

// BoxLinks returns the number of arrows between a box and one other end from
// which they are drawn as one line, and the names of the boxes exempt from
// that: the provider's own, or the shared default for what it does not set.
func BoxLinks(p *Provider, shared *model.Common) (minimum int, skip []string) {
	minimum, skip = p.Tables.BoxLinkMinimum, p.Tables.BoxLinkSkip
	if minimum == 0 {
		minimum = shared.Tables.BoxLinkMinimum
	}
	if skip == nil {
		skip = shared.Tables.BoxLinkSkip
	}
	return minimum, skip
}
