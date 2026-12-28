package interp

import (
	"context"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The reference's caps on the work per attribute. Past them a value stays
// partly resolved.
const (
	maxCalls = 50000
	maxChars = 20000 // of a value to resolve
	maxDepth = 50
)

// ResolveAllVariables is resolve_all_variables, step 2, as the reference runs it
// on a tfdata.json if env.Options.Replay is set and on a fresh plan otherwise.
// See [NewResolveAllVariables].
func ResolveAllVariables(ctx context.Context, st *enrich.State, env enrich.Env) error {
	return NewResolveAllVariables(env.Options.Replay)(ctx, st, env)
}

// NewResolveAllVariables returns resolve_all_variables with a fixed
// already_processed argument, whatever env.Options.Replay says. The argument
// matters in one case: without State.VarFileValues (older dumps), a replay goes
// without the values of variable files, while a fresh run needs them; see
// [ErrVarfilesNotLoaded].
//
// The TF_VAR_ environment variables, in env.Options.TFVars, only reach
// variable_map and all_module, not the metadata.
func NewResolveAllVariables(alreadyProcessed bool) enrich.Step {
	return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
		r := newResolver(st, env)
		if err := loadVariables(st, alreadyProcessed); err != nil {
			return err
		}
		if err := extractLocals(st); err != nil {
			return err
		}
		if err := r.mergeMetadata(); err != nil {
			return err
		}
		if err := r.resolveMetadata(ctx); err != nil {
			return err
		}
		if st.Modules != nil {
			if err := r.injectModuleVariables(); err != nil {
				return err
			}
		}
		if main := st.VariableMap.GetDict("main"); main != nil && env.Options.Debug {
			// Upstream quirk (KW-160): the debug listing changes what it lists.
			main.Set("source", graph.Str("main"))
		}
		return nil
	}
}

// resolver holds what the reference keeps in module globals (_FRV_CACHE,
// _FRV_STACK, _FRV_STATE) for one run of the step.
type resolver struct {
	st  *enrich.State
	env enrich.Env

	cache  map[scoped]string
	active map[scoped]bool
	calls  int  // for the current attribute
	warned bool // of the cap, for the current attribute

	maxCalls, maxChars int
}

// scoped is a text to resolve in the scope of a module.
type scoped struct{ text, module string }

func newResolver(st *enrich.State, env enrich.Env) *resolver {
	return &resolver{
		st: st, env: env,
		cache: map[scoped]string{}, active: map[scoped]bool{},
		maxCalls: maxCalls, maxChars: maxChars,
	}
}

func (r *resolver) warnf(format string, args ...any) {
	r.env.Warnf("resolve_all_variables", format, args...)
}

var (
	varRef       = regexp.MustCompile(`var\.[A-Za-z0-9_\-]+`)
	varObjectRef = regexp.MustCompile(`var\.[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+`)
	dataRef      = regexp.MustCompile(`data\.[A-Za-z0-9_\-.\[\]]+`)
	localRef     = regexp.MustCompile(`local\.[A-Za-z0-9_\-.\[\]]+`)
	moduleRef    = regexp.MustCompile(`module\.[A-Za-z0-9_\-.\[\]]+`)

	// Python's \w is not ASCII only.
	//
	// Upstream quirk (KW-158): only aws_ resources are recognised inside a module;
	// references to those of other providers are taken for outputs.
	moduleResource = regexp.MustCompile(`module\.[\p{L}\p{N}_-]+\.aws_`)
	// Without the hyphen, as one place of the reference has it.
	moduleResourceNoHyphen = regexp.MustCompile(`module\.[\p{L}\p{N}_]+\.aws_`)
)

// resolveMetadata is handle_metadata_vars: it resolves every attribute of every
// node until nothing that looks like a reference is left or nothing changes.
//
// Upstream quirk (KW-156): every attribute becomes text, numbers, lists and objects in
// the form of Python's str(). The correction of KW-156 keeps the value of an
// attribute in which there was nothing to resolve, so that later steps find the
// parts of lists and blocks one by one, with their names.
//
// Upstream quirk (KW-157): "var.", "local.", "data." and "module." count anywhere in the
// text, so "mydata.example.com" becomes `my"UNKNOWN"`.
func (r *resolver) resolveMetadata(ctx context.Context) error {
	clear(r.cache)
	clear(r.active)
	meta, err := required(r.st.Meta, "meta_data")
	if err != nil {
		return err
	}
	for node, v := range meta.All() {
		attributes, err := asDict(v)
		if err != nil {
			return err
		}
		for name, original := range attributes.All() {
			if err := ctx.Err(); err != nil {
				return err
			}
			value := graph.PyStr(original)
			r.calls, r.warned = 0, false
			seen := map[string]bool{}
			for r.hasReference(value) && name != "depends_on" && name != "original_count" {
				if seen[value] {
					r.warnf("Cannot fully resolve %s.%s, unresolved references remain", node, name)
					break
				}
				seen[value] = true
				// Upstream quirk (KW-159): a "module" attribute of the resource itself
				// replaces the name of its module.
				v, err := getItem(attributes, "module")
				if err != nil {
					return err
				}
				module, _, _ := strings.Cut(graph.PyStr(v), "[")
				old := value
				if value, err = r.resolve(value, module, 0); err != nil {
					return err
				}
				if value == old {
					r.warnf("Cannot fully resolve %s.%s, unresolved references remain", node, name)
					break
				}
			}
			if r.st.Corrects(enrich.KW156) && value == graph.PyStr(original) {
				if _, isText := original.(graph.Str); !isText {
					r.st.MarkCorrected(enrich.KW156)
				}
				continue
			}
			if known := r.plannedInstead(node, name, value); known != nil {
				attributes.Set(name, known)
				continue
			}
			attributes.Set(name, graph.Str(value))
		}
	}
	return nil
}

// plannedInstead corrects KW-169 as far as the plan can help: it returns the
// value that the plan has for an attribute of which a data source is a part,
// which reads "UNKNOWN" here, or nil. The links do not depend on the text, as
// they come from the references (KW-197).
func (r *resolver) plannedInstead(node, name, value string) graph.Value {
	if !strings.Contains(value, `"UNKNOWN"`) || !r.st.Corrects(enrich.KW169) || !r.st.Corrects(enrich.KW197) {
		return nil
	}
	planned := r.st.OriginalMeta.GetDict(node).Get(name)
	if carriesNothing(planned) {
		return nil
	}
	r.st.MarkCorrected(enrich.KW169)
	return graph.DeepCopy(planned)
}

// findRefs returns the matches of a pattern for references. The correction of
// KW-157 leaves out those that start in the middle of a name.
func (r *resolver) findRefs(pattern *regexp.Regexp, text string) []string {
	if !r.st.Corrects(enrich.KW157) {
		return pattern.FindAllString(text, -1)
	}
	var found []string
	for _, at := range pattern.FindAllStringIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:at[0]])
		if at[0] > 0 && (strings.ContainsRune("_-.", before) || unicode.IsLetter(before) || unicode.IsDigit(before)) {
			r.st.MarkCorrected(enrich.KW157)
			continue
		}
		found = append(found, text[at[0]:at[1]])
	}
	return found
}

func (r *resolver) hasReference(value string) bool {
	if !r.st.Corrects(enrich.KW157) || !hasReference(value) {
		return hasReference(value)
	}
	found := len(r.findRefs(varRef, value))+len(r.findRefs(localRef, value))+len(r.findRefs(dataRef, value)) > 0 ||
		len(r.findRefs(moduleRef, value)) > 0 && !moduleResource.MatchString(value)
	if !found {
		r.st.MarkCorrected(enrich.KW157)
	}
	return found
}

func hasReference(value string) bool {
	return strings.Contains(value, "var.") ||
		strings.Contains(value, "local.") ||
		strings.Contains(value, "data.") ||
		(strings.Contains(value, "module.") && !moduleResource.MatchString(value))
}

// resolve is find_replace_values: one pass of replacements over a text.
//
// Upstream quirk (KW-159): the cache assumes that the result depends on text and module
// alone, but it also depends on the depth and on what is being resolved.
func (r *resolver) resolve(text, module string, depth int) (string, error) {
	if depth >= maxDepth {
		r.env.Warnf("resolve_all_variables", "Cannot resolve variable after 50 iterations: %s", text)
		return "UNKNOWN", nil
	}
	key := scoped{text, module}
	if value, ok := r.cache[key]; ok {
		return value, nil
	}
	if r.active[key] {
		return text, nil
	}
	r.calls++
	if r.calls > r.maxCalls || utf8.RuneCountInString(text) > r.maxChars {
		if !r.warned {
			r.warnf("variable resolver hit its cost cap (calls>%d or len>%d); leaving '%s' partially resolved.",
				r.maxCalls, r.maxChars, firstChars(text, 60))
			r.warned = true
		}
		return text, nil
	}
	r.active[key] = true
	defer delete(r.active, key)

	stripped := graph.StripVarCurlies(text)
	// All references are collected first; the replacements may remove or add
	// some.
	vars := r.findRefs(varRef, stripped)
	varObjects := r.findRefs(varObjectRef, stripped)
	locals := r.findRefs(localRef, stripped)
	modules := r.findRefs(moduleRef, stripped)
	for i, m := range modules {
		modules[i] = strings.TrimRight(m, "[")
	}

	value := replaceData(r.findRefs(dataRef, stripped), stripped)
	value, err := r.replaceModuleOutputs(modules, value, module, depth)
	if err != nil {
		return "", err
	}
	if value, err = r.replaceVars(vars, varObjects, value, module); err != nil {
		return "", err
	}
	if value, err = r.replaceLocals(locals, value, module); err != nil {
		return "", err
	}
	result := graph.PyStr(value)
	r.cache[key] = result
	return result, nil
}
