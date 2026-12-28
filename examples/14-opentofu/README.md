# OpenTofu instead of Terraform

The [web shop](../02-terraform-aws) once more, planned by OpenTofu. The graph is the same to the byte.

![The same shop, planned by OpenTofu](output/shop-tofu.png)

## Run it

<!-- needs: tofu -->
```sh
gocasso draw --source examples/02-terraform-aws --mockcreds --engine tofu \
  --format png --scale 1 --outfile examples/14-opentofu/output/shop-tofu.png
```

Without `--engine`, gocasso takes Terraform if it is installed and OpenTofu if not. `GOCASSO_ENGINE=tofu` sets it for all runs, and `gocasso doctor` says which would be used and why:

<!-- needs: tofu -->
```sh
gocasso doctor --engine tofu
```

## Compare the two

<!-- needs: tofu, terraform -->
```sh
folder=$(mktemp -d)
gocasso graph --source examples/02-terraform-aws --mockcreds --engine tofu > "$folder/tofu.json"
gocasso graph --source examples/02-terraform-aws --mockcreds --engine terraform > "$folder/terraform.json"
cmp "$folder/tofu.json" "$folder/terraform.json" && echo "the same graph"
```

<!-- output -->
```text
...
the same graph
```

We ran this with OpenTofu 1.13.13 and Terraform 1.17.3.

## Limits

- Files that end in `.tofu` are read as OpenTofu reads them, also in place of a `.tf` file of the same name. Only `--mockcreds` does not look into them: a provider block there that has an `alias` or assumes a role needs a `.tf` file.
- With **plan files** from OpenTofu, `tofu graph` prints a graph of another kind than Terraform, and links that run through variables, locals and outputs are missing. Let gocasso run `tofu` itself, as above, where you can.
