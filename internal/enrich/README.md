# Porting an enrichment step

The reference enriches the graph in eighteen steps, each a Python function that changes one big dict, `tfdata`. We port them one at a time and prove each alone: from the oracle's state after step N-1, the Go step must produce the oracle's state after step N, for all 41 golden cases.

## Recipe

1. Read the original in `reference/terravision-0.60/modules/`. `Steps()` in [steps/pipeline](steps/pipeline/pipeline.go) says which module.
2. Write the function in the package of its group below `steps/`, in a file named after the step:

   ```go
   // FindBidirectionalLinks is find_bidirectional_links.
   func FindBidirectionalLinks(_ context.Context, st *enrich.State, env enrich.Env) error {
   	pairs := graph.MutualPairs(st.Graph)
   	for a, links := range st.Graph.All() {
   		for _, b := range links.All() {
   			if alwaysTwoWay(a, env) || alwaysTwoWay(b, env) { // env.Rules.Tables.BidirectionalNodes
   				pairs.Add(graph.NewSet(graph.Str(a), graph.Str(b)))
   			}
   		}
   	}
   	st.BidirectionalEdges = pairs
   	return nil
   }
   ```

3. Name it in `Steps()`: `{Module: "helpers", Name: "find_bidirectional_links", Run: relations.FindBidirectionalLinks}`. `paritytest.TestSteps` now runs it on every case.
4. Look at the differences:

   ```sh
   go run ./tools/parity -v -step find_bidirectional_links
   go test ./internal/enrich/paritytest -run 'TestSteps/find_bidirectional_links'
   ```

Part of a step, or one that is not registered yet, can be run from a test in an external test package (`package relations_test`) with `paritytest.RunStepParity(t, "add_relations", paritytest.WithStep(work), paritytest.OnlyCases("aws/bastion"))`.

Once neighbouring steps pass, run them in a row, where errors that no single step shows can appear: `paritytest.RunPipelineParity(t, "add_relations", "consolidate_nodes")`, or `go run ./tools/parity -from 5 -to 7`. `paritytest.TestPipeline` runs all of them from each case's input and compares after every step. A run up to step 18 also compares the exported graph with `expected.json` and, byte for byte, `oracle-final.json`.

## What is compared

Every key of the state, including those the step has no business with; a difference there is marked "left alone by the reference" and usually means that a shared value was modified.

| Keys | Comparison |
|---|---|
| `graphdict`, `original_graphdict`, `original_graphdict_with_relations` | Same nodes; links of each as multisets |
| `bidirectional_edges`, `auto_grouped_resources` | As sets |
| Everything else | Same value and type, lists in order. `1`, `1.0`, `True` and `"1"` are four different values |

The order of nodes and dict keys does not fail a test but is counted as "same order". Try to reach it: five cases depend on node order in a later step. It cannot always be had for links, because in 14 cases the reference's own order comes from Python's hash seed.

"Reference acts in" is the number of cases in which the reference's step does anything. Where that is 0 or nearly, passing proves little; write unit tests from the reference's own.

One value is let through: in `aws/sns-sqs-lambda`, step 3 changes `original_graphdict` only because the reference's replay loader shares lists between the two graphs. A live run does not, so leaving it alone passes too, with a note.

## Python in Go

| Python | Go |
|---|---|
| `tfdata["graphdict"]` | `st.Graph`; see the comments on [State](state.go) for the other keys |
| `tfdata["meta_data"][node]` | `st.NodeMeta(node)`; nil reads as empty |
| `key in tfdata` | the field is not nil |
| `for n in list(d)`, `d.items()` | `for n, v := range d.All()`; safe while changing `d` |
| `for x in links` while changing `links` | `links.All()` behaves the same; `links.Slice()` is `list(links)` |
| `a == b`, `x in list`, `if x` | `graph.PyEqual`, `List.Contains`, `graph.Truthy` |
| `str(x)`, `x in str(meta)` | `graph.PyStr`; `graph.PyRepr` for `repr` |
| `copy.deepcopy(x)`, `dict(g)` | `graph.DeepCopy`, `Clone`, `CloneShallow` |
| `helpers.delete_node` and its like | `st.DeleteNode`, `st.RenameNode`, `st.RemoveLink` |
| other functions of `helpers.py` | package graph, with their quirks; the doc comments name the original |
| `AWS_GROUP_NODES` | `env.Rules.Tables.GroupNodes` |
| `click.echo("WARNING...")` | `env.Warnf` |
| `os.environ`, `os.getcwd()` | `env.Options`; the command line fills it |

- `*Names`, `*List`, `*Dict` and `*Set` are references, like Python's. Assigning one shares it. If the reference copies, copy; if it does not, sharing is part of its behaviour.
- The dumps cannot show sharing, so a state loaded from them shares nothing. If the reference changes two metadata entries that were one object since an earlier step, only a run of both steps in a row can reproduce it.
- Copy bugs too, and say so in the function's comment with their entry in `DEVIATIONS.md`: `// Upstream quirk (KW-10): ...`. A test looks for the entry.
- Never iterate over a Go map where the order can reach the result.
- A new key of `tfdata` needs a field in `State` and a line in `bindings`. Unknown keys are kept in `Extras`.

## Correcting a mistake

The port stays as it is. A correction is a branch next to it, behind its ID ([corrections.go](corrections.go)), so that the reference's behaviour can always be had back and proven:

1. Add a constant and a line in the table of `corrections.go`. The ID is that of the entry in `DEVIATIONS.md`.
2. At each place marked with the entry: `if st.Corrects(enrich.KW10) { ... }`, and `st.MarkCorrected(enrich.KW10)` where the result is another than the reference's. `st.Parents`, `st.NodesLike` and `st.SortNodes` do both. Generic operations and handlers get the state, so nothing has to be passed on.
3. Write `testdata/corrections/KW-10/input.json` and `case.json` by hand, record `upstream.json` with `testdata/corrections/record.py`, then `corrected.json` with `GOCASSO_WRITE_CORRECTED=1 go test ./internal/enrich/steps/pipeline -run 'TestCorrections$'`, and read it. More places of one mistake go into `KW-10.<name>`.
4. The same variable with `-run TestGoldenChanges` updates [docs/reference/corrections.md](../../docs/reference/corrections.md). Read what changed in each golden case: that is where a correction shows what it breaks.
5. Update the entry in `DEVIATIONS.md`.

The parity tests run without corrections and must not change.
