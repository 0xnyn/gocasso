# Annotations: say what the code cannot

The same code as in [example 05](../05-plan-file-ci), with a file beside it that has a title, better labels, the customers, a box of our own, and less detail. Then a second file adds the steps of an order as numbers.

| Before | After |
|---|---|
| ![Every resource, with its own name](../05-plan-file-ci/output/orders.png) | ![The way of an order in six steps](output/with-flows.png) |

## A file that is found by itself

[infra/terravision.yml](infra/terravision.yml) is in the folder of the code, so it is used without being named. **The name has to be exactly that**, or `gocasso.yml`; `terravision.yaml` is not looked for. If a folder has both, they are joined, and `gocasso.yml` wins where they differ.

```sh
gocasso draw --source examples/06-annotations/infra \
  --planfile examples/06-annotations/infra/plan.json \
  --graphfile examples/06-annotations/infra/graph.dot \
  --format png,svg --scale 1 \
  --outfile examples/06-annotations/output/found.png
```

| Section | What it does here |
|---|---|
| `title` | The heading |
| `add` | The customers, and `aws_group.fulfilment`, a box |
| `connect` | An arrow from the customers to the API; for a box, what is in it |
| `remove` | Routes, integrations, roles and logs, each with a pattern |
| `update` | Labels for two nodes, and a text on an arrow that is there already |

![The diagram with the first file](output/found.png)

## A file that is named

`--annotate` adds [flows.yml](flows.yml) to the first file. Where both say something, such as the title, the named one wins:

```sh
gocasso draw --source examples/06-annotations/infra \
  --planfile examples/06-annotations/infra/plan.json \
  --graphfile examples/06-annotations/infra/graph.dot \
  --annotate examples/06-annotations/flows.yml \
  --format png,svg --scale 1 \
  --outfile examples/06-annotations/output/with-flows.png
```

Each step is on a node, or on an arrow, written `a -> b`. The numbers go on through all flows, and the legend explains them.

## Check a file

```sh
gocasso validate examples/06-annotations/infra/terravision.yml
gocasso validate examples/06-annotations/flows.yml
```

<!-- output -->
```text
OK: format, title, add, connect, remove, update
OK: format, title, flows
```

This finds wrong sections and steps, not wrong names. If an entry has no effect, look for the name in the output of `gocasso graph`.

## Three things that surprise

1. **`connect` without a text always draws an arrow** in the direction given, also next to one that points the other way. With a text it writes on the arrow that is there.
2. **A name that is not in the graph becomes a node** in `connect`. A warning says so, and names the one that you may have meant.
3. A pattern that matches everything, such as `*`, or `aws_*` in `remove`, is refused with a warning.

[Annotations](../../docs/guide/shape/annotations.md) is the whole guide.
