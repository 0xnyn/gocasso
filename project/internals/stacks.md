# Several root modules: internals

The user side is in [Several root modules](../../docs/guide/inputs/stacks.md).

## In code

`engine.Compile` does all of this for `Input.Stack`, `StackPlans` and `StackMap`, and for a source with several Terragrunt units; pass `Report.Units` on to `RenderOptions.Units`. Below it is `internal/stack`:

```go
s, err := stack.LoadTree(ctx, dir, load)          // or LoadManifest, or PlanTerragrunt
defer s.Close()                                   // after rendering
result, err := stack.Compile(ctx, s, stack.CompileOptions{Steps: steps, Warnings: warn})
state := result.State                             // finished: do not run the pipeline again
state, boxes, err := result.ByUnit()              // for --group-by unit
```

`result.Connections` has all links with their `Precision`, `result.Placeholders` the reasons for missing units, and `result.UnitsOf(node)` the units of a node.

## Wording before the site was reorganised

These passages were reworded or cut on the site. They are kept here as they were.

[Several root modules in one diagram](../../docs/guide/inputs/stacks.md) has the details, and [example 16](https://github.com/0xnyn/gocasso/tree/main/examples/16-multi-unit-stack) shows it.

TerraVision repeats some steps that cannot be repeated for several units, so it may lack links.

TerraVision guesses the links between units from names (KW-74). `--compat terravision` on a folder of units still does, and so does `--correction KW-74=off`.

We compared this with leaving all networks out: the box of a network unit would then be nearly empty, though its subnets are what others depend on.

Terragrunt is asked for the units' dependencies (`terragrunt find --json --dependencies`, checked with 1.2.4).
