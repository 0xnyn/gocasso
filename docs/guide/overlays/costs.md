---
title: "Costs"
description: "Show monthly costs from Infracost on resources and containers."
---

Use this to see what a design costs. Make the file first, by `infracost breakdown --path plan.json --format json --out-file costs.json`. The prices in example 08 are invented.

```sh
example=examples/08-interactive-html-overlays
gocasso draw --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot \
  --cost $example/costs.json --outfile costs.png
```

![Costs as marks](../../img/marks-costs.png)

## The options

`--cost` reads the file. It works with `draw` and `html`; `--marks cost` chooses the amounts on a picture.

## How to read the amounts

The input is the output of `infracost breakdown --format json`, [format version 0.2](https://github.com/infracost/infracost/blob/master/internal/output/output.go).

- Amounts are exact decimals. No price is not the same as a price of zero: there is no amount, and the mark is `?`.
- Parts without a price, and parts billed by a usage that was not given, are listed, and the mark gets a `+`: `$65+`.
- A box has the total of all in it. A resource that is drawn several times counts once. One that is in two boxes counts in each, so boxes side by side can add up to more than the box around them.
- Costs are not divided among copies: each copy of a node group shows the cost of the whole group.

## What can go wrong

- Another 0.x version of the Infracost format gives a note, others an error.
- A `?` in place of an amount means that there is no price.

## Next

- [Marks and the legend](./marks.md)
- [Plan changes](./plan-changes.md)
- [Example 08](../../examples/08-interactive-html-overlays.md)
