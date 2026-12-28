# Corrections, and drawing like TerraVision

gocasso corrects by default what TerraVision is known to get wrong, and can also draw exactly as TerraVision does. The same plan, that of [example 05](../05-plan-file-ci), in three ways:

| Default | `--compat terravision` | `--correction KW-03=off` |
|---|---|---|
| ![One arrow for each link, to what is used](output/default.png) | ![Many arrows go both ways](output/compat.png) | ![Arrows in the directions of TerraVision](output/kw-03.png) |

## Default

```sh
gocasso draw --source examples/05-plan-file-ci/infra \
  --planfile examples/05-plan-file-ci/infra/plan.json \
  --graphfile examples/05-plan-file-ci/infra/graph.dot \
  --title "Default" --scale 1 \
  --outfile examples/10-corrections-and-compat/output/default.png
```

## As TerraVision draws it

```sh
gocasso draw --source examples/05-plan-file-ci/infra \
  --planfile examples/05-plan-file-ci/infra/plan.json \
  --graphfile examples/05-plan-file-ci/infra/graph.dot \
  --title "Like TerraVision" --compat terravision --scale 1 \
  --outfile examples/10-corrections-and-compat/output/compat.png
```

Several arrows now have two heads, such as that between the queue and the dead-letter queue: TerraVision finds the one dependency twice, once from each side. The arrangement on the page is gocasso's own, not TerraVision's.

## With one correction less

Each correction can be switched off by itself. Without KW-03 the arrows have the directions that TerraVision gives them:

```sh
gocasso draw --source examples/05-plan-file-ci/infra \
  --planfile examples/05-plan-file-ci/infra/plan.json \
  --graphfile examples/05-plan-file-ci/infra/graph.dot \
  --title "Directions of TerraVision" --correction KW-03=off --scale 1 \
  --outfile examples/10-corrections-and-compat/output/kw-03.png
```

The worker publishes to the SNS topic. By default the arrow points from the worker to the topic, here from the topic to the worker.

## The list

```sh
gocasso corrections
gocasso corrections --json | grep -c '"id"'
```

The list has the ID of each correction, whether it is on, what it does, and a link to what is wrong. To see which of them one arrow depends on, ask `explain`:

```sh
gocasso explain 'aws_lambda_function.worker -> aws_sns_topic.shop' \
  --source examples/05-plan-file-ci/infra \
  --planfile examples/05-plan-file-ci/infra/plan.json \
  --graphfile examples/05-plan-file-ci/infra/graph.dot
```

<!-- output -->
```text
...
aws_lambda_function.worker -> aws_sns_topic.shop
  Status: in the graph: an arrow
...
  Corrections of TerraVision's mistakes:
    KW-03, an arrow goes from what depends to what it depends on: without it this link would not be there
...
```

## When to use which

| You want | Use |
|---|---|
| A diagram to look at | The default |
| The graph that TerraVision 0.60 makes, for a comparison or while you [move over](../../docs/guide/help/terravision.md) | `--compat terravision` |
| The directions of TerraVision, and all else corrected | `--correction KW-03=off` |
| To rule a correction out as the cause of something odd | `--correction KW-01=off` |

`GOCASSO_CORRECTIONS=KW-03=off` sets it for all runs. A [graph file](../01-quickstart-graph-file) is drawn as you wrote it, so corrections do not change its graph.
