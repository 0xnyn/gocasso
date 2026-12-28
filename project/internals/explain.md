# Why is this in the diagram: internals

The user side is in [Why is this in my diagram?](../../docs/guide/shape/explain.md).

## In Go

```go
report, err := explain.Trace(ctx, st, env) // in place of pipeline.Run(ctx, st, env)
found, err := report.Explain("aws_lb.main")
for _, x := range found {
	fmt.Print(x.Text()) // or x.History, x.Resources, x.Inside, ...
}
```

`Trace` leaves the same finished state as `pipeline.Run`. For a graph file, which no step changes, use `explain.Static`. If the finished graph is changed afterwards, as `--simplified` does, call `report.Observe(explain.StepSimplify, st, env)`. The link from compute to a NAT gateway, which only that view has, then has its route as the reason.

For any other name the error is a `*explain.NotFoundError` with up to five similar names. `report.ExplainAll(names...)` answers several: each has its own answer or error, `Planned` with the resources that an address without index or a module means, and the error it returns joins those of the unknown ones.

## How it knows

The steps say nothing about what they do. `Trace` compares the graph before and after each and finds out which names and links replace which. It keeps one copy of the graph, and the record of changes.

| What | How it is found | Certain |
|---|---|---|
| Which step added or removed something | Comparison | Yes. For eight golden cases the record is compared with the reference's own graph after each step |
| Which handler and operation, in step 10 | The step is run one operation at a time. The result is the same in all 41 golden cases | Yes |
| Automatic or your annotations, in step 8 | The step is run once for each | Yes |
| Merged resources | The table that the step leaves | Yes |
| Copies and variants | The way in which steps make names, and the rule tables | Almost: two resources with one label in different modules can be confused, as the reference itself does |
| Another new name for a node | Same type, or same links, and no other candidate. The text says "as it seems" | No. No golden case needs it |
| The attribute behind a link of step 5 | Searched for again, more simply than the step does | Mostly |

Limits:

## Wording before the site was reorganised

These passages were reworded or cut on the site. They are kept here as they were.

See [Why is this in the diagram?](../../docs/guide/shape/explain.md)

`internal/explain` answers where

TerraVision's rules use the second name;

The steps say nothing about what they do. Steps 3 and 16 are single functions for each provider. The reason given for what they do is general.
