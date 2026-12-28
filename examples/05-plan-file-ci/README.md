# From plan files, as in CI

Many pipelines run `terraform plan` anyway. gocasso can draw from its result, so the step that draws needs **no Terraform, no credentials and no network**. That is also the way to draw code that you do not trust, since a plan runs the providers and programs that the code names.

![Orders come in through an API and wait in a queue](output/orders.png)

## Make the files

Where the credentials are, in the folder of the code:

<!-- skip: it needs an AWS account -->
```sh
terraform init
terraform plan -out=tfplan
terraform show -json tfplan > plan.json
terraform graph > graph.dot
```

`plan.json` has the resources, `graph.dot` what depends on what. Both are in [infra](infra) already. We made them with placeholder credentials:

<!-- skip: it makes files that are in the repository -->
```sh
examples/make-plan.sh examples/05-plan-file-ci/infra
```

## Draw them

Where there are none:

```sh
gocasso draw --source examples/05-plan-file-ci/infra \
  --planfile examples/05-plan-file-ci/infra/plan.json \
  --graphfile examples/05-plan-file-ci/infra/graph.dot \
  --title "Orders" --format png,svg --scale 1 \
  --outfile examples/05-plan-file-ci/output/orders.png
```

<!-- output -->
```text
Using pre-generated plan and graph files. No Terraform commands will be executed.
...
```

All three of `--source`, `--planfile` and `--graphfile` are needed: the code has names and references that a plan lacks. `--source` is the folder that the plan was made in.

## How to read the arrows

An arrow goes from what depends to what it depends on. So the route and the integration point at the API that they belong to, although a request goes from the API through them to the function. [Example 06](../06-annotations) leaves these parts out and draws the way of an order.

## What to know

- **`plan.json` can have secrets in clear**, also those that Terraform marks as sensitive. In a pipeline, let the artifact expire soon and do not make it public. The picture has names and arrows only.
- Give `--outfile` an extension. Without one the provider is added, `orders-aws.png`, and the next step may not find the file.
- The footer has the time. Set `SOURCE_DATE_EPOCH`, in seconds since 1970, and the same plan gives the same file every time.

  ```sh
  export SOURCE_DATE_EPOCH=0
  draw() {
    gocasso draw --source examples/05-plan-file-ci/infra \
      --planfile examples/05-plan-file-ci/infra/plan.json \
      --graphfile examples/05-plan-file-ci/infra/graph.dot --outfile "$1"
  }
  folder=$(mktemp -d)
  draw "$folder/one.svg"
  draw "$folder/two.svg"
  cmp "$folder/one.svg" "$folder/two.svg" && echo "the same"
  ```

  <!-- output -->
  ```text
  ...
  the same
  ```

[Example 12](../12-ci-github-actions) puts this into GitHub Actions and pre-commit.
