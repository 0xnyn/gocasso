---
title: "Annotate a diagram"
description: "Add a title, people, labels and numbered steps in a file beside the code."
---

Terraform knows your resources. It does not know who uses them, what they are for, or in which order things happen. In this tutorial you add that to a diagram, in a file beside the code.

**You need** gocasso and the gocasso repository, and no Terraform: the code of [example 05](https://github.com/0xnyn/gocasso/tree/main/examples/05-plan-file-ci) comes with its plan. Work on a copy, in the top folder of the repository:

```sh
mkdir -p orders
cp examples/05-plan-file-ci/infra/* orders/
```

You will draw a few times. Save the command as `draw-orders.sh`:

[//]: # (file: draw-orders.sh)

```sh
gocasso draw --source orders --planfile orders/plan.json --graphfile orders/graph.dot \
  --outfile orders.png "$@"
```

```sh
sh draw-orders.sh
```

Look at `orders.png`: a queue, two functions, a table, and more detail than most readers want.

## 1. Find the names

Annotations use the names in the graph:

```sh
gocasso graph --source orders --planfile orders/plan.json --graphfile orders/graph.dot
```

Most are the addresses in your code. Some are not: a load balancer is called after its kind, so `aws_lb.main` is now `aws_alb.main`, and in several subnets it is `aws_alb.main~1`, `~2` and so on. Either name works in an annotation.

## 2. A title, and less detail

Save this as `orders/terravision.yml`. A file with exactly this name, or `gocasso.yml`, is found by itself:

[//]: # (file: orders/terravision.yml)

```yaml
format: 0.3
title: How an order is taken

remove:
  - aws_apigatewayv2_route.*
  - aws_apigatewayv2_integration.*
  - aws_iam_role.*
  - aws_cloudwatch_log_group.*
```

```sh
sh draw-orders.sh
```

`*` stands for any text. The diagram is smaller, but the API is alone now: its link to the function ran through the integration.

## 3. The people, and the missing link

What is not in the code has to be added before anything can connect to it:

[//]: # (file: orders/terravision.yml)

```yaml
format: 0.3
title: How an order is taken

add:
  tv_aws_users.customers: {}

connect:
  tv_aws_users.customers:
    - aws_apigatewayv2_api.orders: places an order
  aws_apigatewayv2_api.orders:
    - aws_lambda_function.intake

remove:
  - aws_apigatewayv2_route.*
  - aws_apigatewayv2_integration.*
  - aws_iam_role.*
  - aws_cloudwatch_log_group.*

update:
  aws_apigatewayv2_api.orders:
    label: Orders API
  aws_sqs_queue.failed:
    label: Orders that failed five times
  aws_sqs_queue.orders:
    edge_labels:
      - aws_lambda_function.worker: up to 10 at a time
```

```sh
sh draw-orders.sh
```

There are two ways to put text on an arrow:

- `connect` **draws** an arrow, with or without text. If there is one already, the text goes on that.
- `update` with `edge_labels` only writes on an arrow that **is there**.

## 4. The steps

Numbers tell a reader where to start. They can go into the same file, or into another that you name. Save this as `flows.yml`:

[//]: # (file: flows.yml)

```yaml
format: 0.3
flows:
  order:
    description: A customer places an order
    steps:
      - resource: tv_aws_users.customers -> aws_apigatewayv2_api.orders
        xlabel: Order
        detail: The shop's page sends the order to the API
      - resource: aws_lambda_function.intake
        xlabel: Check
        detail: The function checks it and puts it in the queue
      - resource: aws_lambda_function.worker
        xlabel: Store
        detail: The worker takes it from there and stores it
```

```sh
sh draw-orders.sh --annotate flows.yml
```

Both files count: title and labels are from the first, the steps from the second.

## 5. Check it

`validate` finds mistakes in the file. Given the graph, it also finds steps that would have no number:

```sh
gocasso graph --source orders --planfile orders/plan.json --graphfile orders/graph.dot \
  --outfile orders.tvg.json
gocasso validate flows.yml --graph orders.tvg.json
```

[//]: # (output)

```text
...
OK: format, flows
```

You have made an annotated `orders.png`. Commit `terravision.yml` with the code, and every later diagram has your additions.

## Next

- [Annotations](../guide/shape/annotations.md): every section, the patterns, and what surprises
- [AI suggestions](../workflows/ai/suggestions.md): let a language model propose labels and steps
