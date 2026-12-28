# Fixture recorders

Python scripts that run functions of the pinned reference and record what they return, for the differential tests of `internal/enrich`. Development tools, not part of the product. The golden cases themselves come from [tools/oracle](../oracle/README.md).

```sh
tools/fixtures/regenerate.sh check                 # record again and compare; exit 1 if anything differs
tools/fixtures/regenerate.sh write relations       # replace the files of one group
tools/fixtures/handlers-azure-gcp/regenerate.sh    # the Azure and GCP handlers; always writes
tools/fixtures/run shaping/record.py 500 9 /tmp/x.gz   # one script, with other arguments
```

They need [uv](https://docs.astral.sh/uv/) and the reference checkout, set up as for the oracle, and use its environment. Seeds are fixed, so the output is the same every time. All groups together take about eight minutes, half of that for `pipeline`.

| Group | Records | Into |
|---|---|---|
| `annot` | `annotations.py`, `agentcore_project.py`: the calls that the reference's own tests make (`harvest.py`) and random ones (`rec.py`); PyYAML on whole files and fragments (`yamlrec.py`) | `steps/annot/testdata` |
| `expand` | Steps 9, 12 and 13 and their parts: random (`gen.py`) and chosen (`edge.py`) states | `steps/expand/testdata` |
| `handlers` | AWS handlers and generic operations: by hand (`hand.py`), random (`gen.py`); `ast.literal_eval` (`lit2.py`) | `steps/handlers/aws/testdata`, `internal/graph/testdata` |
| `handlers-azure-gcp` | The same for Azure and GCP; `int()` (`ints.py`) | `steps/handlers/{azure,gcp}/testdata`, `internal/graph/testdata` |
| `interp` | `interpreter.py`, `plan_resolver.py`: the reference's own scenarios and random states | `steps/interp/testdata` |
| `pipeline` | All steps in a row on golden inputs that were shuffled or annotated: a digest after every step, and the export | `steps/pipeline/testdata` |
| `relations` | Steps 4, 5, 14 and 15. The generator of the inputs was not kept, so `rerecord.py` runs the recorded inputs again | `steps/relations/testdata` |
| `shaping` | Steps 7, 11, 17 and 18, `--simplified` | `steps/shaping/testdata` |

`steps/` is `internal/enrich/steps/`.

Not used by `regenerate.sh`, kept for questions about the reference:

- `handlers/orders.py`, `alt.py`, `stats.py`: how results spread over hash seeds, and what a fixture file covers. Run them from their folder.
- `interp/joins.py`: how many plan resources get another block's attributes (KW-12). `interp/shape_parse.py` and `shape_cmp.py`: whether python-hcl2 4.3 and 8.2 lead to other metadata.

For a longer search with other inputs, record to a temporary file and name it in the variable that the group's test reads: `GOCASSO_VARIANTS` (pipeline), `GOCASSO_CASES` (AWS handlers), `GOCASSO_CASES_AZURE`, `GOCASSO_CASES_GCP`, `RELATIONS_FIXTURE`, `GOCASSO_SHAPING_REFERENCE`.
