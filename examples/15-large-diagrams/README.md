# Large diagrams

A real project with nested modules: 97 resources are drawn. It is one of the recorded projects that gocasso is tested with, from [testdata](../../testdata/golden/aws/nested-modules), a `tfdata.json` that needs no Terraform to draw.

## Three levels of detail

```sh
for detail in full standard services; do
  gocasso draw --source testdata/golden/aws/nested-modules/input.tfdata.json \
    --title "Nested modules: $detail" --detail $detail --scale 1 \
    --outfile examples/15-large-diagrams/output/$detail.png
done
```

| `--detail` | Shows | Good for |
|---|---|---|
| `full`, the default | Everything | Working on the network; large screens |
| `standard`, the same as `--simplified` | No networks and no IAM detail; copies of a resource as one | A review, a README |
| `services` | One icon for each kind of resource, with their number | A slide |

**`services`**

![Each service once, with a count](output/services.png)

**`standard`**

![Each resource once, without networks](output/standard.png)

**`full`**

![Every resource in its subnet](output/full.png)

## What helps

1. **Leave things out.** Try `--simplified` first. Then remove what your readers do not need with an [annotation file](../06-annotations): roles, log groups and route tables are most of the lines in many diagrams.
2. **Draw less at a time.** One diagram for each root module or environment reads better than one for all.
3. **Take SVG or the page.** SVG stays sharp at any size. The page of `gocasso html` has search and zoom, and shows the connections of what you click:

   ```sh
   gocasso draw --source testdata/golden/aws/nested-modules/input.tfdata.json \
     --title "Nested modules" --detail standard --format svg \
     --outfile examples/15-large-diagrams/output/standard.svg
   ```

4. **Try the other layout.** With Graphviz installed, `--layout dot` arranges things differently, sometimes with fewer crossings:

   <!-- needs: dot -->
   ```sh
   gocasso draw --source testdata/golden/aws/nested-modules/input.tfdata.json \
     --title "Nested modules, by Graphviz" --detail standard --layout dot \
     --outfile "$(mktemp -d)/dot.png"
   ```

   `gocasso doctor` lists the layouts that your build has.
5. **Arrange it by hand** as the last step, in draw.io, and [keep that](../09-drawio-roundtrip) when the code changes.

`--iconsize` and `--fontsize` change how much room each resource takes. A picture of more than 100 megapixels is an error that names a `--scale` that fits. More than 10,000 nodes are refused unless you raise `GOCASSO_MAX_NODES`.
