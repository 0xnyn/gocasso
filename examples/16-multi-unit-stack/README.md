# Several units, one diagram

Five Terragrunt units, each with its own state: a network, a database, a queue, an API and alarms. gocasso draws them as one architecture. The database of one unit is in the subnets of another, because its `terragrunt.hcl` says so.

![The five units as one architecture](output/orders.png)

## Run it

The plans are in this folder already, so this needs neither Terragrunt nor an account:

```sh
gocasso draw --source examples/16-multi-unit-stack/live \
  --stack-plans examples/16-multi-unit-stack/plans \
  --title "Orders" --format png,svg --scale 1 \
  --outfile examples/16-multi-unit-stack/output/orders.png
```

<!-- output -->
```text
...
Warning: 1 connection between units could not be followed to a resource at each end: alarms -> app: no resource is known to use an output of the unit
Wrote examples/16-multi-unit-stack/output/orders.png
Wrote examples/16-multi-unit-stack/output/orders.svg
```

With your own units, `terragrunt run --all --json-out-dir plans plan` writes such a folder.

## Or let gocasso plan

Leave out `--stack-plans`, and gocasso plans the units itself, in the order of their dependencies. You need Terragrunt, Terraform and a network for the AWS provider, but no account. The picture is the same:

<!-- needs: terragrunt, terraform -->
```sh
gocasso draw --source examples/16-multi-unit-stack/live --mockcreds \
  --title "Orders" --scale 1 \
  --outfile examples/16-multi-unit-stack/output/orders.png
```

## A box for each unit

Who owns what, and what is affected by a change?

```sh
gocasso draw --source examples/16-multi-unit-stack/live \
  --stack-plans examples/16-multi-unit-stack/plans --group-by unit \
  --title "Orders, by unit" --format png,svg --scale 1 \
  --outfile examples/16-multi-unit-stack/output/units.png
```

![A box for each unit, with dashed lines between them](output/units.png)

A dashed line goes to the unit that is needed. It is there if no arrow between resources says it already.

## What to look at

| In the diagram | In the code |
|---|---|
| PostgreSQL in both private subnets | `subnet_ids = dependency.network.outputs.private_subnet_ids` in [database](live/database/terragrunt.hcl), and the output in [network](modules/network/main.tf) |
| An arrow from the function to the queue, and to the database | Both come in one input, `settings`, in [app](live/app/terragrunt.hcl) |
| "alarms → app" is only in the legend | [alarms](live/alarms/terragrunt.hcl) names the unit in `dependencies`, and uses none of its outputs. A line between two resources would be a guess |

Ask where an arrow is from:

```sh
gocasso explain 'aws_lambda_function.api -> aws_sqs_queue.shipments' \
  --source examples/16-multi-unit-stack/live \
  --stack-plans examples/16-multi-unit-stack/plans
```

<!-- output -->
```text
...
  Between units:
    app: aws_lambda_function.api -> messaging: aws_sqs_queue.shipments (environment). Wired by app var.settings <- messaging output.queue_url (terragrunt app/terragrunt.hcl:32)
```

## Without Terragrunt: remote state

[remote-state](remote-state) has two root modules, and `app` reads the state of `network` with `terraform_remote_state`. [stack.yml](remote-state/stack.yml) lists them with their plans. The code does not say whose state it is, as the bucket is a variable. [state-map.yml](remote-state/state-map.yml) does:

```sh
gocasso draw --stack examples/16-multi-unit-stack/remote-state/stack.yml \
  --stack-map examples/16-multi-unit-stack/remote-state/state-map.yml \
  --title "Worker" --scale 1 \
  --outfile examples/16-multi-unit-stack/output/remote-state.png
```

![The instance of one root module in the subnet of the other](output/remote-state.png)

Leave out `--stack-map`, and the instance is outside the network, with a warning that names the data source.

[Several root modules in one diagram](../../docs/guide/inputs/stacks.md) has all of this in detail.

## Where the plans are from

[make-plans.sh](make-plans.sh) makes them with placeholder credentials. Plans have all values in clear, passwords too, so do not commit those of real code.
