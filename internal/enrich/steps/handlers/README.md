# Resource handlers

Ports `resource_transformers.py`, the dispatchers in `graphmaker.py` and `resource_handlers.py`, and `resource_handlers_aws.py`. Three pipeline steps come out of it:

| Step | Reference | What runs |
|---:|---|---|
| 3 | `handle_special_cases` | The provider's own function |
| 10 | `handle_special_resources` | Every entry of `env.Rules.Handlers` whose pattern occurs in a type of the node list, in table order: its transformations and its function |
| 16 | `match_resources` | The provider's own function |

```go
reg := handlers.NewRegistry()
awshandlers.Register(reg)
if err := reg.Validate("aws"); err != nil { ... }
specialCases, specialResources, matchResources := handlers.NewSteps(reg)
```

The steps look at the provider detected in the state. For one without registered functions they return an `enrich.ErrNotImplemented`, which a parity run counts as "not implemented", never as a pass.

## Adding a provider

Make a subpackage, `azure` or `gcp`, that exports only `Register(reg handlers.Registry)`:

```go
func Register(reg handlers.Registry) {
	reg.RegisterSteps("gcp", handleSpecialCases, matchResources)                    // steps 3 and 16
	reg.RegisterGenerator("gcp", "generate_zone_node_name", generateZoneNodeName)   // for *_generator parameters
	reg.Register("gcp", "gcp_link_igms_to_subnet_zones", linkIGMsToSubnetZones)     // additional_handler_function
}
```

- Both kinds of function go by their Python names, which must be in the provider's `HandlerFunctions` table. A wrong name, a double registration or a nil function is reported by `Validate` and by every step.
- `Validate("gcp")` also checks that every function and generator the handler table names is there, and that every transformation has the right arguments.
- A handler function is an `enrich.Step`; a `Generator` gets the child's name and its metadata, which may be nil.
- Generators are looked up in the functions of all providers, AWS first, then GCP, then Azure, as upstream does. Handler functions are looked up in the detected provider's only.

Then test as `aws/parity_test.go` does: run the steps on all cases, require a pass from your provider's, and show the rest as pending.

## Where Python raises

Ported code indexes dicts deep inside loops. Where the original would stop with a `KeyError` or `TypeError`, call `handlers.Raise`; it panics with a `*Fault`, and `Guard`, which the registry puts round every function, returns that as the step's error. Any other panic passes through. `Raise` must not be reached outside a guarded function.

| Python | Go |
|---|---|
| `tfdata["graphdict"][node]` | `handlers.Links(st, node)`; `st.Graph.Get(node)` where the node must exist |
| `copy.deepcopy(tfdata["meta_data"].get(node, {}))` | `handlers.CopyMeta(st, node)` |
| `tfdata["meta_data"].get(node, {}).get(key)` | `handlers.Meta(st, node).Get(key)`, which raises if the entry is not a dict |
| `tfdata["meta_data"][node] = meta` | `handlers.SetMeta(st, node, meta)` |
| `transformers._boxes_above` | `handlers.BoxesAbove` |
| `helpers.consolidated_node_check` | `handlers.ConsolidatedNode` |
| `helpers.check_variant` | `handlers.CheckVariant` |
| the subnet id test of the expansions | `handlers.SubnetReferences`, `handlers.SubnetIDMatches` |
| `v in (None, "", [])` | `handlers.IsUnset` |
| `ast.literal_eval` | `graph.LiteralEval` |

## Transformations

Each of the seventeen operations is an exported function too, with all parameters spelled out: Go has no defaults, so the comments give the reference's. From a table they are called by `ApplyTransformations`, which takes names, types and defaults from `env.Common.Transformers`. A new operation needs an entry there and a case in `operation` in `pipeline.go`.

The step `group_repeated_types` (`steps/shaping`) is one call of `AutoGroupByType`:

```go
handlers.AutoGroupByType(st, env, nil, 3, minimum, logicalGroupType)
```

## Tests

- `aws/parity_test.go`: steps 3, 10 and 16 on the golden cases, order included.
- `aws/differential_test.go`: every function and operation against recorded results of the Python one, from hand-written cases, which include the reference's own tests, and from random ones. The errors have to agree as well.
- `handlers_test.go`: registry and dispatch.
