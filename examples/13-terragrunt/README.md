# Terragrunt

A unit with a stream of events, a function that reads it and an archive. gocasso sees the `terragrunt.hcl` and plans through Terragrunt, which passes the inputs.

![Events go to a function and to an archive](output/events.png)

## Run it

You need Terragrunt 0.50 or later, Terraform 1.4 or later, and a network for the AWS provider. No AWS account:

<!-- needs: terragrunt, terraform -->
```sh
gocasso draw --source examples/13-terragrunt/live/events --mockcreds \
  --title "Events" --format png,svg --scale 1 \
  --outfile examples/13-terragrunt/output/events.png
```

We ran this with Terragrunt 1.2.4.

## What to look at

- **Firehose points at the stream**, as it depends on it, though the events go from the stream through it to the bucket.
- `consumer = "billing"` is only in [terragrunt.hcl](live/events/terragrunt.hcl). The label "Lambda Consumer" comes from the name in the code; with `gocasso html` you find the value in the attributes.
- The source stays as it is: there is no `.terragrunt-cache` afterwards, because gocasso plans in a private copy.

## Several units

If `--source` is a folder above several units, such as `live`, each is planned and all are drawn as one diagram, linked by what goes from the outputs of one into the inputs of another. [Example 16](../16-multi-unit-stack) shows it.

## A double slash

`../../modules//events` works as well as `../../modules/events`, also with `--mockcreds`. You need it if a module uses others beside it: Terragrunt then copies all of `modules`.
