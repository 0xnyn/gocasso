package handlers

import (
	"errors"
	"fmt"
	"slices"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// Generator names the box to put between a parent and a child, from the child's
// name and metadata, which may be nil. It may use [Raise].
type Generator func(node string, meta *graph.Dict) string

// Registry holds the functions of each provider: what the reference's
// resource_handlers_<provider> modules are. Make one with [NewRegistry]; copies
// share their content. Fill it before use: it is not locked.
//
// The register methods do not fail. What is wrong with a registration is
// reported by [Registry.Validate], and by every step made from the registry.
type Registry struct{ content *registryContent }

type registryContent struct {
	providers map[string]*providerFunctions
	problems  []error
}

type providerFunctions struct {
	known        []string // the names the rules allow
	functions    map[string]enrich.Step
	generators   map[string]Generator
	specialCases enrich.Step
	match        enrich.Step
}

// NewRegistry returns an empty registry.
func NewRegistry() Registry {
	return Registry{&registryContent{providers: map[string]*providerFunctions{}}}
}

func (r Registry) problem(format string, args ...any) {
	r.content.problems = append(r.content.problems, fmt.Errorf("handlers: "+format, args...))
}

// provider returns the entry to register in, or nil for an unknown provider.
func (r Registry) provider(name string) *providerFunctions {
	if p := r.content.providers[name]; p != nil {
		return p
	}
	table, err := rules.Lookup(name)
	if err != nil {
		r.problem("%w", err)
		return nil
	}
	p := &providerFunctions{
		known:      table.HandlerFunctions,
		functions:  map[string]enrich.Step{},
		generators: map[string]Generator{},
	}
	r.content.providers[name] = p
	return p
}

// checkName returns the provider's entry if the name can be registered.
func (r Registry) checkName(provider, name string, missing bool) *providerFunctions {
	p := r.provider(provider)
	switch {
	case p == nil:
		return nil
	case missing:
		r.problem("%s function %s is nil", provider, name)
	case !slices.Contains(p.known, name):
		r.problem("%s has no function %s upstream", provider, name)
	case p.functions[name] != nil || p.generators[name] != nil:
		r.problem("%s function %s is registered twice", provider, name)
	default:
		return p
	}
	return nil
}

// Register adds a function that handler entries of the provider can name as
// their additional_handler_function. The name is the Python one and must be in
// the provider's [rules.Provider].HandlerFunctions.
func (r Registry) Register(provider, name string, fn enrich.Step) {
	if p := r.checkName(provider, name, fn == nil); p != nil {
		p.functions[name] = Guard(fn)
	}
}

// RegisterGenerator adds a function that parameters ending in _generator can
// name. The rules for names are those of [Registry.Register].
func (r Registry) RegisterGenerator(provider, name string, fn Generator) {
	if p := r.checkName(provider, name, fn == nil); p != nil {
		p.generators[name] = fn
	}
}

// RegisterSteps sets the provider's own part of two steps: its
// handle_special_cases (step 3) and match_resources (step 16).
func (r Registry) RegisterSteps(provider string, specialCases, matchResources enrich.Step) {
	p := r.provider(provider)
	switch {
	case p == nil:
	case specialCases == nil || matchResources == nil:
		r.problem("%s: a step is nil", provider)
	case p.match != nil:
		r.problem("%s steps are registered twice", provider)
	default:
		p.specialCases, p.match = Guard(specialCases), Guard(matchResources)
	}
}

// Validate checks that the registrations so far are right and that, for each
// provider given, nothing is missing that its handler entries name.
func (r Registry) Validate(providers ...string) error {
	errs := slices.Clone(r.content.problems)
	for _, name := range providers {
		table, err := rules.Lookup(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		p := r.content.providers[table.Name]
		if p == nil || p.match == nil {
			errs = append(errs, fmt.Errorf("handlers: the steps of %s are not registered", name))
		}
		for _, h := range table.Handlers {
			if h.Function != "" {
				if _, err := r.function(table.Name, h.Function); err != nil {
					errs = append(errs, fmt.Errorf("handler %s: %w", h.Pattern, err))
				}
			}
			for _, t := range h.Transformations {
				if _, err := bind(r, rules.Transformers(), t); err != nil {
					errs = append(errs, fmt.Errorf("handler %s: %w", h.Pattern, err))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// registered returns the functions of a provider. If it has none, the error is
// an [enrich.ErrNotImplemented], so that a parity run counts its cases as not
// implemented rather than as failed or passed.
func (r Registry) registered(provider string) (*providerFunctions, error) {
	if r.content == nil {
		return nil, errors.New("handlers: the registry was not made with NewRegistry")
	}
	if err := errors.Join(r.content.problems...); err != nil {
		return nil, err
	}
	if provider == "" {
		return nil, errors.New("handlers: provider detection has not been run")
	}
	p := r.content.providers[provider]
	if p == nil || p.match == nil {
		return nil, fmt.Errorf("handlers of provider %s: %w", provider, enrich.ErrNotImplemented)
	}
	return p, nil
}

// function finds an additional_handler_function: in the provider's module only.
func (r Registry) function(provider, name string) (enrich.Step, error) {
	if p := r.content.providers[provider]; p != nil && p.functions[name] != nil {
		return p.functions[name], nil
	}
	return nil, r.missing(name, provider)
}

// generator finds a function named by a parameter: in the modules of all
// providers, AWS first, then GCP, then Azure, whatever the diagram's provider.
func (r Registry) generator(name string) (Generator, error) {
	order := []string{"aws", "gcp", "azure"}
	for _, provider := range order {
		if p := r.content.providers[provider]; p != nil && p.generators[name] != nil {
			return p.generators[name], nil
		}
	}
	for _, provider := range order {
		if p := r.content.providers[provider]; p != nil && p.functions[name] != nil {
			return nil, fmt.Errorf("%s function %s does not generate names", provider, name)
		}
	}
	return nil, r.missing(name, order...)
}

// missing tells a function that is not ported from one that does not exist.
func (r Registry) missing(name string, providers ...string) error {
	for _, provider := range providers {
		if table, err := rules.Lookup(provider); err == nil && slices.Contains(table.HandlerFunctions, name) {
			return fmt.Errorf("%s function %s: %w", provider, name, enrich.ErrNotImplemented)
		}
	}
	return fmt.Errorf("could not resolve function %q; it exists in none of the handler modules", name)
}
