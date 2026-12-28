# Overlays: internals

The user side is in the overlay pages, such as [Marks and the legend](../../docs/guide/overlays/marks.md).

```
state file ─ ReadState ────┐
SARIF, Checkov, Trivy ─────┼─> Overlay ─┐
  ReadFindings, Scan       │            ├─ Index.Place ─> Placed: facts by drawn node
finished state ─ NewIndex ─┴─> Index  ──┘
```

All of it is in `internal/overlay`.

## Use

```go
page, notes, err := engine.NewPage(ctx, st, engine.PageOptions{
	StateFile:     "state.json",              // or "" for none
	FindingsFiles: []string{"results.sarif"},
})
// notes are sentences for the user. page.Overlays holds the facts.
index := overlay.NewIndex(st, nil) // nil: all nodes of the graph
for _, o := range page.Overlays {
	placed := index.Place(o)
	for _, f := range placed.Nodes["aws_subnet.p[0]~1"] {
		// f.Address is "aws_subnet.p[0]"; f.Rows have Label, Text or Value,
		// Severity, Link and Where.
	}
	badge := placed.Badge("aws_subnet.p[0]~1") // Count and worst Severity
}
```

A program outside `internal/engine` gets the overlays from `engine.NewPage` and hands the same `Page` to `engine.Render` for the `html` format.

| Field of `Placed` | Holds |
|---|---|
| `Nodes` | Facts by drawn node; each names the resource it is about |
| `Resources` | Facts by Terraform address, drawn or not |
| `Undrawn` | Addresses with facts that no node shows |
| `Unknown` | Facts about addresses that the code does not have |
| `Missing` | Resources without a fact, if the overlay is `Complete`: not deployed |

Resources are those of the base graph. A step that renames a node gives its attributes the new name too, but that name is no resource.

`Index.WhyNotDrawn(address)` says why a resource has no node: its type is hidden, the annotations remove it, it is part of a node that is not drawn, its block is not in the code, or a step left it out as a detail of others, such as an attachment that becomes an arrow. For hidden types, make the index with `overlay.Visible(st)` in place of `nil`; `engine.NewPage` does.

A test checks every managed resource of all golden plans, with and without the corrections: it is on a node, or there is the right reason (`TestEveryPlannedResource`).

A node can stand for several resources and a resource can have several nodes. `Index.Sources(node)` and `Index.Nodes(address)` give both directions.

An address from outside is matched by `Fact.Match`: `ByInstance` (exactly this instance; for states), `ByResource` (without an index, all instances) or `ByName` (type and name in any module; Trivy).

## Sources

`Scan` runs Checkov or Trivy if one is on the `PATH`, for at most ten minutes. The plan is written to a private temporary folder. Whether a scanner uses the network is up to the scanner.

## Changes, drift and costs

The page shows all three, and other formats one of them as signs ([usage](../../docs/guide/start/how-it-works.md)). Each gives an `Overlay` like the others, a report for programs, and a `Mark` for each node: a short text, a tone that stands for a colour, and a title in words. Marks are not badges, which count findings.

```go
r := overlay.NewRedactor(st, false)
x := overlay.NewPlanIndex(st, nil) // not NewIndex: see below

plan := overlay.ReadPlan(st, r)
plan.Summary()                     // "1 to create, 1 to update, 2 to replace, 1 to delete"
on := plan.Place(x)
on.Marks()["aws_alb.elb~1"]        // {Text: "~", Tone: "update", Title: "update: 1, replace: 1, no change: 1"}
on.NotDrawn                        // changes that no node shows

drift, err := overlay.ReadDrift(st, state, r) // state from ReadState
drift.Entries                      // differs, only in state, only in code
drift.Marks(x.Place(drift.Overlay))

costs, err := overlay.ReadCosts("infracost.json", data, r)
sums := costs.Place(x, st.Graph, overlay.BoxesOf(st))
sums.Containers["aws_vpc.main"].Monthly // *big.Rat, or nil if not known
```

### Changes

### Drift

### Costs

## Add a source

Write a function that returns an `Overlay` and call it in `engine.NewPage`:

```go
return overlay.Overlay{
	ID: "policy", Title: "Policy", Source: "opa",
	Facts: []overlay.Fact{{
		Address: "aws_db_instance.main",
		Rows:    []overlay.Row{{Label: "Owner", Text: "data team"}},
	}},
}, nil
```

The page adds a tab and a button for it. Set `Badge` to mark nodes. Pass text from outside through the redactor.

## Secrets

## Wording before the site was reorganised

These passages were reworded or cut on the site. They are kept here as they were.

`NewIndex` takes such a node for one that has no resource; `NewPlanIndex` does not.

- A resource whose block is gone from the code is in the plan, but not in Terraform's graph, and `build.MakeGraph` refuses the plan. Set `st.PlannedResources = overlay.DrawableChanges(plan)` between `build.New` and `build.MakeGraph`. The resource is then in `NotDrawn`.

| `Differs` |

| `OnlyInState` |

| `OnlyInCode` |

A state overlay has no secrets, so these are not compared; `NotCompared` has the attributes. A resource that was moved is found under its earlier address. `Outside` is what the plan itself says was changed outside Terraform.

`Monthly` is nil, and the mark is `?`.

`Index` tries these in turn

[as far as they can be recognised](../../docs/guide/overlays/secrets.md)

see [Overlays](../../docs/guide/output/../overlays/secrets.md)

An overlay is a set of facts about Terraform addresses: deployed values, security findings, planned changes, drift and costs. It knows nothing about pictures.
