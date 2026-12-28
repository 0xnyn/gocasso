# Deviations from TerraVision

Every place where TerraVision's behaviour looks wrong, in one list, with a decision for each and, once it is closed, what gocasso does instead.

Parity testing uses TerraVision's output as the oracle, and some of that output is wrong. Without this list a port either copies the mistakes or drifts from the oracle with no record of why.

This is the living register. It started as a copy of part 9 of the planning notes, which recorded what an audit of TerraVision found; changes are made here. "Part N" and "appendix" below mean parts of those notes, which are not in the repository.

**State:** the enrichment steps are ported with their mistakes, all 41 golden graphs are equal ([project/parity.md](project/parity.md)), and 141 corrections apply on top by default; KW-74, about several Terragrunt units, and KW-211, about addresses of sources, are not among the steps ([docs/reference/corrections.md](docs/reference/corrections.md)). The profile `terravision` switches all of them off. KW-01 to KW-80 describe TerraVision v0.56.4; those with a place in section 18 were met again in v0.60.0 while porting. KW-81 and up describe v0.60.0.

## 1. How to read it

**Evidence**

| Mark | Meaning |
|---|---|
| ran | Reproduced by an audit agent executing the real code (v0.56.4) on a scratch copy |
| read | Established by reading the source |
| upstream | Acknowledged in an upstream issue |

Reproductions used hand-made inputs or replayed fixtures. They show what the code does, not how often users meet it.

**In goldens:** whether an expected test output encodes the behaviour. "Yes" means that fixing it changes a fixture's expectation.

**Upstream:** an issue number, "0.60" if the unreleased v0.60.0 fixes it, or a dash if we found no sign upstream knows.

**Disposition**

| Disposition | Meaning |
|---|---|
| **By design** | The typed architecture cannot express the bug. Nothing to decide; it is fixed from the first commit |
| **Fix** | We do the correct thing. If it changes a golden expectation, the fixture is marked as deviating |
| **Parity, then fix** | Reproduce upstream's output first so the fixture passes, then correct it in the corrections milestone with before-and-after examples |
| **Decide** | A judgement call about what a good diagram is. Needs the maintainers' view on real examples |
| **Keep** | Arguably wrong, but we keep it |

The default rule: bugs that are **not** in a golden file are simply not ported. Bugs that **are** in a golden file are reproduced first and corrected deliberately, so the corpus stays a usable oracle throughout.

**Status** says where an entry stands since M10. The correction of an entry has its ID, so that of KW-10 is `enrich.KW10` in the code and `KW-10` in options, and its example is in `testdata/corrections/KW-10`.

| Status | Meaning |
|---|---|
| open | Reproduced as it is |
| corrected by default | There is a correction, and it applies unless it is switched off |
| corrected-optional | There is a correction, which has to be switched on. There is none now |
| wontfix | Stays, for the reason given |
| corrected in every profile | gocasso differs from TerraVision here even with `--compat terravision` |
| cannot reproduce | No input was found that shows it; what was tried is said |
| right by construction | gocasso never had it; the test named shows it |
| reproduced | In a part other than enrichment, looked at in M10, and still so in full or in part |

**Priority (Pri)**

| Priority | Meaning | Corrected |
|---|---|---|
| **P0** | The diagram states something false about the architecture, or the tool damages, leaks or silently loses something | First, straight after parity (M10a). Before v1.0 |
| **P1** | Wrong, but narrower in reach or easy to notice | Next (M10b). Before v1.0 |
| **P2** | Rare or cosmetic | With the feature it belongs to, otherwise after v1.0 |

Priority applies to every entry. It orders the corrections work and, for "By design" entries, says how important the regression test is.

**Parity comes first.** For anything a golden file encodes, we reproduce upstream's output, prove parity, and only then correct it, P0 before P1. Entries that no golden file encodes are simply built right the first time; there is nothing to be in parity with.

Totals for KW-01 to KW-80: **35 P0, 33 P1, 12 P2.** Section 17 adds 132 more, with priorities as proposed; section 2 counts them all. Of the 35 P0 entries:

- 4 are certainly encoded in golden files and wait for parity (KW-01, 02, 03, 05), and 2 more may be (KW-21, 24);
- KW-12 is encoded too, but cannot be reproduced without porting the bug itself, so its fixtures are marked as deviating from the start;
- 2 belong to features that land in M9 (KW-43 with AI suggestions, KW-77 with the HTML page) and are built right there;
- the rest are correct from the first commit that touches them.

## 2. Summary

| Area | Entries | By design | Fix | Parity, then fix | Decide | Keep |
|---|---|---|---|---|---|---|
| Graph semantics | 9 | 1 | 1 | 3 | 4 | 0 |
| References and matching | 8 | 7 | 1 | 0 | 0 | 0 |
| Instances and placement | 8 | 3 | 4 | 1 | 0 | 0 |
| Handlers and rules | 9 | 4 | 4 | 0 | 0 | 1 |
| Annotations | 8 | 3 | 5 | 0 | 0 | 0 |
| AI | 4 | 2 | 2 | 0 | 0 | 0 |
| Graph format | 4 | 1 | 2 | 0 | 1 | 0 |
| Rendering | 9 | 6 | 3 | 0 | 0 | 0 |
| MCP server | 7 | 6 | 1 | 0 | 0 | 0 |
| Ingestion | 10 | 6 | 4 | 0 | 0 | 0 |
| Security and privacy | 4 | 0 | 4 | 0 | 0 | 0 |
| **Total** | **80** | **39** | **31** | **4** | **5** | **1** |

The entries of section 17 are not counted above.

**By status**, all entries:

| Status | P0 | P1 | P2 | Total |
|---|---|---|---|---|
| corrected by default | 42 | 102 | 25 | 169 |
| corrected-optional | 0 | 0 | 0 | 0 |
| corrected in every profile | 2 | 0 | 2 | 4 |
| right by construction | 13 | 11 | 5 | 29 |
| reproduced | 0 | 0 | 0 | 0 |
| cannot reproduce | 0 | 1 | 3 | 4 |
| wontfix | 0 | 2 | 7 | 9 |
| open | 0 | 0 | 0 | 0 |
| **Total** | **57** | **116** | **42** | **215** |


Five entries needed a decision, and have one: section 14.

## 3. Graph semantics

What the diagram says about the architecture. These matter most, and most are in the goldens.

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-01 | P0 | <a id="kw-01"></a>**False two-way arrows.** The raw graph stores dependency -> dependent; the relationship scan adds dependent -> dependency and never checks for the opposite edge. Mutual pairs go from 0 to 227 across the fixtures; 130 remain in the output (260 of 1,151 edges) | ran | Yes | Partly (#304 made redraws consistent) | Parity, then fix | corrected by default, [fixture](testdata/corrections/KW-01) |
| KW-02 | P0 | <a id="kw-02"></a>Pairs such as a Lambda and its permission, or a VM and its NIC, are therefore drawn as two-way | ran | Yes | - | Parity, then fix (follows KW-01) | corrected by default, with KW-01 |
| KW-03 | P0 | <a id="kw-03"></a>**Forced directions invert meaning.** An EC2 instance that uses an RDS endpoint is drawn RDS -> EC2; a Lambda that publishes to SNS is drawn SNS -> Lambda | ran | Yes | - | **Decide** | corrected by default, [fixture](testdata/corrections/KW-03), [profile](testdata/corrections/KW-03.profile), [references](testdata/corrections/KW-03.references). Load balancers and automatic annotations have a direction of their own |
| KW-04 | P0 | <a id="kw-04"></a>The same edge can flip twice and end the other way round, depending on whether the node has an unrelated outgoing edge | ran | Possibly | - | By design (direction is decided once) | corrected by default, [fixture](testdata/corrections/KW-04) |
| KW-05 | P0 | <a id="kw-05"></a>**One node per service family for the whole diagram.** An application LB and a network LB become a single `aws_lb.elb` with the last one's attributes. Same for ECS, SNS, API Gateway, log groups | ran | Yes | #346 for GCP; Azure already opted out for load balancers | **Decide** | corrected by default, [fixture](testdata/corrections/KW-05), [subnets](testdata/corrections/KW-05.subnets) |
| KW-06 | P1 | <a id="kw-06"></a>**Implied connections link to every node of a type.** A Lambda whose environment merely mentions `certificate_arn` links to every certificate in the graph | ran | Possibly | - | **Decide** (proposal: same module or VPC only) | corrected by default, [fixture](testdata/corrections/KW-06) |
| KW-07 | P1 | <a id="kw-07"></a>**Automatic annotations invent resources.** Every Lambda gets a log group, every ECS or EKS service an ECR repository, every API Gateway a mobile client, every GCE instance a logging sink | read | Yes | - | **Decide** (proposal: keep, marked as inferred, with a switch) | corrected by default, [fixture](testdata/corrections/KW-07) |
| KW-08 | P1 | <a id="kw-08"></a>A phantom target `aws_iam_group.of_services` is added to shared services on every AWS diagram and never created as a node. It dangles in all 31 AWS fixtures | ran | Yes | - | Parity, then fix | corrected by default, [fixture](testdata/corrections/KW-08) |
| KW-09 | P2 | <a id="kw-09"></a>`--simplified` connects every compute node to every NAT gateway | read | No | 0.60 reworks simplified mode | Fix | corrected by default, in the simplified view, `TestSimplifiedGatewaysOfTheNetwork` |

## 4. References and matching

How edges are found. Almost all of this disappears with parsed addresses and exact matching.

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-10 | P0 | <a id="kw-10"></a>Prefix matching: a reference to `aws_instance.web` also links `aws_instance.web_admin` | ran | Unknown | - | By design | corrected by default, [fixture](testdata/corrections/KW-10) |
| KW-11 | P0 | <a id="kw-11"></a>Hyphenated names are truncated by `\w+` regexes: `aws_vpc.my-vpc` is read as `aws_vpc.my` | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-11) |
| KW-12 | P0 | <a id="kw-12"></a>**6% of plan-to-source joins attach another resource's attributes** (41 of 693), mostly in remote modules | ran | Yes (module-sources, wordpress, nested-modules, eks-managed-nodes) | - | By design; affected fixtures marked as deviating | corrected by default, [fixture](testdata/corrections/KW-12) |
| KW-13 | P0 | <a id="kw-13"></a>Resources in nested modules get no source data at all | ran | No fixture covers it | - | By design | corrected by default, [fixture](testdata/corrections/KW-13) |
| KW-14 | P0 | <a id="kw-14"></a>Module references link *every* resource of the calling module to every target: a Cartesian product | read | Possibly | - | By design (references are followed per expression) | corrected by default, [fixture](testdata/corrections/KW-14) |
| KW-15 | P1 | <a id="kw-15"></a>Data sources inside modules are never injected; `count` data sources match only a literal `[0]`; a reference to `data.aws_lb.main2` injects `aws_lb.m` | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-15) |
| KW-16 | P1 | <a id="kw-16"></a>A data source shares the address of a managed resource with the same type and name, because `data.` is stripped | read | No | - | By design (`Mode` is part of the address) | corrected by default, [fixture](testdata/corrections/KW-16): the links are the resource's own; the data source itself is left out, with a warning |
| KW-17 | P1 | <a id="kw-17"></a>The hidden-node check compares addresses with type names and never matches | ran | Unknown | - | Fix | wontfix: see the note below the table |

KW-17 stays as it is. The hidden types are left out when the diagram is drawn, so nothing false is shown. If the check in step 5 worked, later steps would lose links that they follow through hidden nodes: tried on the goldens, `aws/s3-notification-lambda` loses the link from the bucket to the function that it triggers.

## 5. Instances and placement

`count`, `for_each`, and resources drawn once per subnet or zone.

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-18 | P0 | <a id="kw-18"></a>Explicit cross-index references vanish: `w[0]` pointing at `subnet.s[1]` gets no edge, because `~1` is not `~2` | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-18) |
| KW-19 | P0 | <a id="kw-19"></a>Dotted `for_each` keys are cut at the dot: `this["a.x"]` and `this["a.y"]` merge | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-19) |
| KW-20 | P1 | <a id="kw-20"></a>Sorting is lexical (`x~1, x~10, x~2`), so positional mapping is wrong from ten instances | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-20) |
| KW-21 | P0 | <a id="kw-21"></a>`min_capacity` is used as the instance count: min 2 / desired 5 / max 10 draws 2. Any attribute named `min_capacity` triggers expansion, so a DynamoDB table with `min_capacity = 3` becomes three tables | ran | Possibly | - | Fix | corrected by default, [fixture](testdata/corrections/KW-21) |
| KW-22 | P1 | <a id="kw-22"></a>Synthetic counts miss resources inside modules and land on an unrelated root resource of the same type | ran | No | - | Fix | corrected by default, [fixture](testdata/corrections/KW-22) |
| KW-23 | P0 | <a id="kw-23"></a>A node group in a subset of the VPC's subnets ends in no subnet. M10: only if the ids of the subnets do not start with `subnet-`, or are unknown; otherwise step 16 puts the copies back | ran | No | #354 (item 3) | Fix | corrected by default, [fixture](testdata/corrections/KW-23) |
| KW-24 | P0 | <a id="kw-24"></a>**Unknown IDs act as wildcards**: on a fresh plan, a node group listing two private subnets also gets a copy in the public subnet | ran | Possibly | #354 (item 3) | Fix | corrected by default, [fixture](testdata/corrections/KW-24) |
| KW-25 | P1 | <a id="kw-25"></a>A resource in subnets in two zones nests one zone's boxes inside the other | upstream | No | 0.60 (#313) | Parity, then fix (take the 0.60 behaviour) | right by construction: a box has one parent in the scene, `TestInvariants`; copies in some subnets of a for_each stay there, [fixture](testdata/corrections/KW-106.subnets) |

## 6. Handlers and rules

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-26 | P0 | <a id="kw-26"></a>Handlers trigger on substrings: the `aws_lb` handler also runs for `aws_lb_target_group`; `aws_vpc` also matches `aws_vpc_endpoint` | read | n/a | - | By design | corrected by default, [fixture](testdata/corrections/KW-26) |
| KW-27 | P1 | <a id="kw-27"></a>Icon variants are chosen by keyword anywhere in the stringified attributes: a SQL Server database tagged `mysql-migration` is drawn as MySQL | ran | No | - | Fix (match the specific attribute) | corrected by default, [fixture](testdata/corrections/KW-27) |
| KW-28 | P0 | <a id="kw-28"></a>Variants skip resources in modules, or strip the module prefix and merge two modules' resources. M10: the second half is not reached, as the types of resources in modules never match; they just have no variant | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-28) |
| KW-29 | P1 | <a id="kw-29"></a>Azure: VMs in zone 1 of different subnets share one zone box, which sits in both subnets; VMs use `zone1`, scale sets `zone_1` | ran, upstream | Yes (azure-appgw-lb) | #344 | Fix | corrected by default, [fixture](testdata/corrections/KW-29) |
| KW-30 | P1 | <a id="kw-30"></a>GCP: all load balancers merge into one box; no shared-services box | upstream | Unknown | #346 | Fix | corrected by default, [fixture](testdata/corrections/KW-30). Google Cloud still has no box of shared services: nothing false is shown without one |
| KW-31 | P1 | <a id="kw-31"></a>EFS: a Fargate task links to a mount target that is not a node, so the arrow is not drawn | upstream | Yes (wordpress) | #343 | Fix | corrected by default, with KW-49, [fixture](testdata/corrections/KW-49.efs) |
| KW-32 | P2 | <a id="kw-32"></a>`DISCONNECT_LIST` clears edges that the next step re-adds | ran | Unknown | - | By design | wontfix: the links are in the code, so that a later step finds them again is right, and the list has no use |
| KW-33 | P2 | <a id="kw-33"></a>The customer-gateway handler never fires for the automatically added gateway, because handlers only see plan nodes. Its unit test passes by bypassing the dispatcher | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-33). The made-up gateway is marked, and not in the export (KW-07) |
| KW-34 | P2 | <a id="kw-34"></a>NAT gateways are split per subnet only when the subnet's *name* contains `public_subnets` | read | Possibly | - | Keep at first (name heuristics are replaced by the route-table test where one exists) | wontfix: not taken over; v0.60 reads the route tables |

Further operation-level defects, all "Fix" and none in goldens as far as known: `link_by_metadata_pattern` creates edges to a bare type name; `create_transitive_links` with removal loses all but one target; `bidirectional_link` links every mount target to every file system; `duplicate_sg_connections` invents node names. They are fixed as each operation is ported, with a test each.

## 7. Annotations

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-35 | P0 | <a id="kw-35"></a>**`*.logs` matches every node.** Wildcards are prefix tests on the text before the first `*`; in `remove` this pattern deletes the whole graph. The docs say it means "ending with .logs" | ran | No | - | Fix (real globs; refuse a match-everything pattern) | corrected by default, [fixture](testdata/corrections/KW-35) |
| KW-36 | P1 | <a id="kw-36"></a>Wildcards differ by section: prefix in `connect`/`remove`, substring in `update`, never matching in `connect` labels | ran | No | - | Fix (one rule) | corrected by default, [fixture](testdata/corrections/KW-36) |
| KW-37 | P1 | <a id="kw-37"></a>`--annotate` replaces `terravision.yml`; the docs say it merges | read | No | - | Fix (merge) | corrected by default, `TestAnnotationFilesOfTheSource` |
| KW-38 | P2 | <a id="kw-38"></a>`fontsize` and `iconsize` are dropped whenever an AI file is present | ran | No | - | By design | right by construction: `Suggestion.Apply` in `internal/ai` keeps them |
| KW-39 | P2 | <a id="kw-39"></a>Unsupported format versions are reported as ignored, then used | ran | No | - | Fix | corrected by default, `TestVersionAndTextsOfAnnotationFiles`: such a file is left out, alone or next to others, for a folder, plan files and a stack |
| KW-40 | P1 | <a id="kw-40"></a>Annotations are applied twice when an AI file exists, which puts back a group member that placement had removed | ran | No | - | By design (one application point) | right by construction: the user's annotations are applied once, `Suggestion.Apply` in `internal/ai` |
| KW-41 | P1 | <a id="kw-41"></a>Discovery is by suffix: `old-terravision.yml` is picked up; a module's `terravision.yml` overrides `--annotate` | ran | No | - | By design (exact names, root only) | corrected by default, `TestAnnotationFilesOfTheSource` |
| KW-42 | P1 | <a id="kw-42"></a>No strict parsing: unknown keys are ignored; a malformed flow raises an internal error at draw time | ran | No | - | Fix | corrected by default, `TestUnknownSectionOfAnnotations`: an unknown section and a malformed flow give a warning. Graph files were strict already |

## 8. AI

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-43 | P0 | <a id="kw-43"></a>**AI output can change the graph.** The validator accepts `remove`, `disconnect` and arbitrary `add`; an AI file with `remove: ["aws_*"]` passed and emptied the graph. The constitution forbids this | ran | No | - | By design (a suggestion type with no such fields) | right by construction: `TestNoSuggestionHarmsTheGraph` |
| KW-44 | P1 | <a id="kw-44"></a>A saved `terravision.ai.yml` is re-applied on later runs without revalidation | read | No | - | By design | right by construction: `TestSavedFileIsRevalidated` |
| KW-45 | P1 | <a id="kw-45"></a>The README, comments, tag values and all resource names are sent to the model verbatim; the constitution says "only minimal aggregate metadata" | read | n/a | - | Fix (state plainly what is sent; preview flag) | right by construction: `TestPromptHasNoSecrets`; `--ai-preview` shows what is sent, which still has names, comments and the README |
| KW-46 | P2 | <a id="kw-46"></a>Ollama's host and model can only be changed by editing the installed package | read | n/a | - | Fix (with AI suggestions, M9) | right by construction: `--ollama-host`, `--ollama-model`; `TestConfig` |

## 9. Graph format

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-47 | P2 | <a id="kw-47"></a>A `.tvg.json` file cannot state its version or carry `$schema`; adding `$schema` produces one node per character | ran | n/a | - | Fix (accept and ignore `$schema`; optional envelope) | corrected in every profile: `graph.FileContent` ignores `$schema` and reads the envelope `{"version": "1", "graph": {...}}`, `TestFormOfTheFile` |
| KW-48 | P1 | <a id="kw-48"></a>The main CLI does not validate addresses or duplicates in graph files; the MCP server and the skill's validator do | ran | n/a | - | By design (one validator) | corrected by default, `TestCorrectionsOfFiles`: what `validate` finds errors in is not drawn. A target listed twice is a warning in both |
| KW-49 | P1 | <a id="kw-49"></a>Exports contain dangling targets; the loader compensates with a heuristic | read | Yes | 0.60 fixes some (#304) | Fix | corrected by default, [fixture](testdata/corrections/KW-49): a target that is no node gives way to the copies of the resource, or becomes a node. The loader still adds nodes, for files from elsewhere |
| KW-50 | P0 | <a id="kw-50"></a>Invented types (`aws_alb`, `aws_rds_postgres`) are indistinguishable from real Terraform types | upstream | Yes | 0.60 (#255, renamed `tv_...`) | **Decide**: adopt the 0.60 names from the start (recommended) | corrected in every profile: the export has the `tv_` names |

## 10. Rendering

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-51 | P0 | <a id="kw-51"></a>**draw.io containers never nest.** The parser expects a JSON shape Graphviz does not emit; the unit test invents that shape. Moving a VPC leaves its subnets behind | ran | n/a | - | By design | right by construction: `TestEveryDiagram` in `internal/render/drawio` |
| KW-52 | P0 | <a id="kw-52"></a>Flow badges are not embedded in SVG or HTML; they point at a temp file | ran | n/a | 0.60 | By design | right by construction: no output has a path of this machine: `TestEveryDiagram`, `checkSVG` in `TestInvariants` |
| KW-53 | P0 | <a id="kw-53"></a>GCP output differs between runs (random node IDs) | ran | n/a | - | By design | right by construction: `TestDeterministic`, `TestStableIDs` |
| KW-54 | P1 | <a id="kw-54"></a>Every subnet gets the green public style in draw.io; GCP's black edges and coloured peering lines are lost | read | n/a | - | Fix | right by construction: `internal/render/drawio/drawio.go:228`, `edges.go:22`; `TestEveryDiagram` |
| KW-55 | P2 | <a id="kw-55"></a>A flow badge replaces an NSG badge on the same node | read | n/a | - | By design (badges are a list) | right by construction: `TestBadge` |
| KW-56 | P1 | <a id="kw-56"></a>A shared-service edge is never rescued by `ALWAYS_DRAW_LINE` because of operator precedence (`A or B and C`) | read | n/a | - | Fix | corrected by default: `mayConnect` in `internal/scene/build/plan.go` draws the arrow if either end is of a type in `ALWAYS_DRAW_LINE`, and `gocasso validate` no longer says that it is missing (`TestSharedServiceArrows`). `build.Options.Reference` gives the reference's result (`TestPlanMatchesReference`) |
| KW-57 | P1 | <a id="kw-57"></a>Box clamping can shrink a box below its contents, invert it, or leave its label behind | read | n/a | - | By design (invariant tests) | right by construction: `TestInvariants` |
| KW-58 | P1 | <a id="kw-58"></a>`svg_inline` and DOT outputs contain absolute local icon paths | read | n/a | - | By design | right by construction: `TestEveryDiagram`, `checkSVG`; there is no DOT output |
| KW-59 | P2 | <a id="kw-59"></a>Help text states default sizes that are not the real defaults | read | n/a | - | Fix | right by construction: the help has the real sizes and limits, `TestHelp` |

Three smaller differences in draw.io files, found with draw.io itself and without a number of their own: TerraVision's tables give a Lambda function and an ACM certificate green, where AWS has orange and red, and IAM policies the picture of a role or of IAM as a whole. `correctAWS` in `internal/render/drawio/shapes.go` corrects these in every profile; `TestSpecificShapes`.

## 11. MCP server

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-60 | P0 | <a id="kw-60"></a>Project A's `terravision.yml` is applied to project B | ran | n/a | - | By design | right by construction: `TestAnnotationFilesStayWithTheirProject` |
| KW-61 | P0 | <a id="kw-61"></a>A title set in one call appears on another project's next diagram | ran | n/a | - | By design | right by construction: `TestNothingIsSharedBetweenCalls` |
| KW-62 | P0 | <a id="kw-62"></a>Font and icon sizes persist into later calls | ran | n/a | - | By design | right by construction: `TestNothingIsSharedBetweenCalls` |
| KW-63 | P0 | <a id="kw-63"></a>Relative `source` paths resolve against the output directory in two tools; every shipped manifest sets `--output-dir ./diagrams` | ran | n/a | - | By design | right by construction: `TestPathsStartFromTheLaunchDirectory` |
| KW-64 | P1 | <a id="kw-64"></a>Concurrent `render_graph` calls can overwrite each other's graph file | ran (forced timing) | n/a | - | By design | right by construction: `TestConcurrentCallsWithOneName` |
| KW-65 | P1 | <a id="kw-65"></a>The time limit does not apply, because tools run in worker threads | read | n/a | - | By design (`context`) | right by construction: `TestEngineEndsWithTheCall` |
| KW-66 | P0 | <a id="kw-66"></a>`diagram_file` returns unrelated JSON or YAML files that sit in the output folder | ran | n/a | - | Fix (only files this server wrote) | right by construction: `TestRefusedPaths` |

## 12. Ingestion

| ID | Pri | Behaviour | Evidence | In goldens | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|---|
| KW-67 | P0 | <a id="kw-67"></a>`name = var.name` passed into a module resolves to `"UNKNOWN"` | ran | Possibly | - | By design (no interpreter) | corrected by default, [fixture](testdata/corrections/KW-67) |
| KW-68 | P0 | <a id="kw-68"></a>A value such as `db.local.example.com` in a project with no locals exits the program | ran | No | - | By design | corrected by default, [fixture](testdata/corrections/KW-68) |
| KW-69 | P1 | <a id="kw-69"></a>`terraform.tfvars` overrides `--varfile` in the interpreter, the reverse of Terraform | ran | No | - | By design | corrected by default, `TestVariableFileOrder` |
| KW-70 | P1 | <a id="kw-70"></a>`--graphfile` without `--planfile` is silently ignored and Terraform runs | ran | No | - | Fix | right by construction: `TestCheckInputs` |
| KW-71 | P0 | <a id="kw-71"></a>With `--planfile`, a mistyped `--source` path is sent to registry.terraform.io | ran | No | - | By design (no registry client) | right by construction: `TestNothingLeavesForNonsense` |
| KW-72 | P1 | <a id="kw-72"></a>Plan-file mode re-downloads modules the user already has | ran | No | 0.60 (#48) | By design | right by construction: `TestAdoptsWhatTerraformHas` |
| KW-73 | P1 | <a id="kw-73"></a>The module cache never refreshes; its key omits the version constraint, and omits `?ref=` when there is a subfolder | ran | No | - | By design (no cache) | corrected by default, `TestExactCache`: a folder for each version and ref; what can change is fetched again after a day, and the old one is used if that fails |
| KW-74 | P2 | <a id="kw-74"></a>Terragrunt cross-unit edges are guessed from output names and attached to every resource in the consumer | ran | No | - | Fix (with multi-unit Terragrunt, M9; Part 12) | corrected by default (KW-74, a correction of the engine and not of a step), `internal/stack`, `TestConnections`, `TestLikeOneRootModule`, `TestStackLinksUnits` |
| KW-75 | P1 | <a id="kw-75"></a>Provider detection counts files, not resources, in its confidence; two detectors can disagree | ran | No | - | Fix (one detector, from the plan) | corrected by default, `TestProviderOfThePlan`, `TestProvidersDisagree`. The number called confidence is as it was; nothing uses it |
| KW-76 | P2 | <a id="kw-76"></a>The binary-plan check cannot fire: the file is opened as text and fails first | ran | No | - | Fix | right by construction: `TestLoad` in `internal/ingest/plan` |

## 13. Security and privacy

| ID | Pri | Behaviour | Evidence | Upstream | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-77 | P0 | <a id="kw-77"></a>The interactive HTML embeds plan values with no redaction; `after_sensitive` is never consulted; `user_data` is decoded for display | read | 0.60 redacts state values (#316) | Fix (redact by default everywhere) | right by construction: `TestSecretsStayOut`. Limits: by default only secrets that are marked or can be recognised are hidden, `TestSweepStandard`; `--redact strict` hides all texts but names and a few kinds of values, `TestStrictHidesEverything` |
| KW-78 | P0 | <a id="kw-78"></a>`tfdata.json` holds the full plan in clear, default permissions, in the working directory | read | - | Fix (redacted bundle, mode 0600) | corrected in every profile: `overlay.DumpRedactor` hides secrets in the whole dump, mode 0600, `TestDumpHasNoSecrets`; a replay gives the same graph, `TestDumpReplaysToTheSameGraph`. Only `--debug-unredacted` leaves them in clear, whatever the profile |
| KW-79 | P0 | <a id="kw-79"></a>The tool writes into the user's source directory and rewrites `.tf` files for Terraform Cloud projects | read | #84 (closed) | Fix (Part 4, section 3.2) | right by construction: `TestSourceUntouched` |
| KW-80 | P0 | <a id="kw-80"></a>Vendor icons, d3 and draw.io-derived tables ship with no licence notices | read | #334 touches icon provenance | Fix | right by construction: `TestNotices`, `gocasso icons licenses`; the notices of linked Go modules are another matter |

## 14. The five decisions

These are judgement calls about what a good architecture diagram shows. All five are made. For KW-03, 05, 06 and 07 the orchestrator of this project's coding agents switched the recommendation on, on the strength of before-and-after pictures; the project's owner had handed over the judgement and can take it back: with `--correction KW-05=off` for one run, or by setting `Optional` for it in `internal/enrich/corrections.go`. KW-50 was decided before the port.

| ID | Question | Decided |
|---|---|---|
| KW-03 | Should arrows follow the dependency (consumer -> thing consumed), follow a per-type table of "data flow" as today, or be configurable? | Dependency direction by default; a small, reviewed table of exceptions where convention is strong (users -> CDN -> origin) |
| KW-05 | One icon per service family for the whole diagram, or one per real resource? | One per resource, consolidating only the *sub-resources* of each (a load balancer with its own listeners and target groups). Whole-family collapse moves to the reduced-detail view |
| KW-06 | Keep keyword-implied links at all? | Keep, scoped to the same module or network |
| KW-07 | Keep invented supporting resources (log groups, registries, clients)? | Keep, drawn as inferred, off with a flag, and never exported as if they were in the plan |
| KW-50 | Use upstream's 0.60 `tv_` names for invented types? | Yes, from the first release. Read the old names |

## 15. Closed entries

An entry stays in its table above when it closes, and gets a row here: those that are corrected by default. "Fixtures that deviate" are the golden cases whose graph would be another without the correction; [corrections.md](project/internals/corrections.md) lists every change.

| ID | Closed in | What gocasso does | Fixtures that deviate | Test |
|---|---|---|---|---|
| KW-01 | M10, not released | A dependency gives one arrow, not one each way | gcp/gcp-us10-lb-http | `TestCorrections/KW-01` |
| KW-04 | M10, not released | The direction of a link is decided once | none | `TestCorrections/KW-04` |
| KW-08 | M10, not released | The shared services box lists only nodes that exist | 32 cases, see corrections.md | `TestCorrections/KW-08` |
| KW-10 | M10, not released | A reference is to the resource it names, not to all whose names contain it | none | `TestCorrections/KW-10` |
| KW-11 | M10, not released | Names in references are read to their end, hyphens included | none | `TestCorrections/KW-11` |
| KW-12 | M10, not released | A resource gets the attributes of its own block in the source | none | `TestCorrections/KW-12` |
| KW-13 | M10, not released | Resources more than one module deep get the attributes of their block | none | `TestCorrections/KW-13` |
| KW-14 | M10, not released | An argument of a module call links only the resources that use it | none | `TestCorrections/KW-14` |
| KW-18 | M10, not released | A reference to another index, such as x[1] in y[0], is a link | none | `TestCorrections/KW-18` |
| KW-19 | M10, not released | For_each keys with a dot are kept whole | none | `TestCorrections/KW-19` |
| KW-20 | M10, not released | Numbered copies and subnets are ordered by number, 2 before 10 | none | `TestCorrections/KW-20` |
| KW-21 | M10, not released | The number of instances is the one wanted, not the minimum capacity | none | `TestCorrections/KW-21` |
| KW-23 | M10, not released | A resource in some of the subnets stays in those | aws/eks-basic | `TestCorrections/KW-23` |
| KW-24 | M10, not released | A subnet whose id is not known yet holds only what names it | aws/eks-basic | `TestCorrections/KW-24` |
| KW-26 | M10, not released | Rules apply to the types they name, not to names that contain them | none | `TestCorrections/KW-26` |
| KW-27 | M10, not released | A variant is chosen by the attribute that decides it, not by any text | gcp/gcp-three-tier-webapp | `TestCorrections/KW-27` |
| KW-28 | M10, not released | A variant keeps its module, and resources in modules have variants | aws/nested-modules | `TestCorrections/KW-28` |
| KW-35 | M10, not released | A pattern in annotations is a glob, and one that matches everything is refused | none | `TestCorrections/KW-35` |
| KW-36 | M10, not released | Patterns mean the same in every section of the annotations | none | `TestCorrections/KW-36` |
| KW-67 | M10, not released | An argument name = var.name of a module call has the value of the caller | none | `TestCorrections/KW-67` |
| KW-68 | M10, not released | A text such as db.local.example.com does not end the run | none | `TestCorrections/KW-68` |
| KW-81 | M10, not released | Each reference in a text is looked up with its own index | none | `TestCorrections/KW-81` |
| KW-88 | M10, not released | A module's output refers to resources of that module | none | `TestCorrections/KW-88` |
| KW-89 | M10, not released | An unknown object in the output of terraform graph links nothing | none | `TestCorrections/KW-89` |
| KW-94 | M10, not released | Only a null_resource is dropped, with the links to it | none | `TestCorrections/KW-94` |
| KW-98 | M10, not released | Links follow the node when it is drawn as a variant | none | `TestCorrections/KW-98` |
| KW-108 | M10, not released | A parent without attributes does not end the run | none | `TestCorrections/KW-108` |
| KW-110 | M10, not released | Copies go to the parents of the resource, not of others with longer names | aws/wordpress | `TestCorrections/KW-110` |
| KW-114 | M10, not released | The copy of a security group holds all members with its number, and the rest stay in the group | none | `TestCorrections/KW-114` |
| KW-115 | M10, not released | Security groups are found by address when they are split | none | `TestCorrections/KW-115` |
| KW-117 | M10, not released | A scaling target passes a count to its own services | none | `TestCorrections/KW-117` |
| KW-118 | M10, not released | An autoscaling group in several subnets leaves ECS clusters alone | none | `TestCorrections/KW-118` |
| KW-119 | M10, not released | A mount target is linked to its own file system (with KW-05) | none | `TestCorrections/KW-119` |
| KW-120 | M10, not released | Node groups, profiles and tags belong to the EKS cluster they name | none | `TestCorrections/KW-120` |
| KW-125 | M10, not released | A load balancer is linked to the ECS services that use its target groups (with KW-05) | aws/nested-modules, aws/wordpress | `TestCorrections/KW-125` |
| KW-126 | M10, not released | Only an implied image repository gives way to the declared ones | none | `TestCorrections/KW-126` |
| KW-129 | M10, not released | An attribute that is only known after apply does not count as true | aws/secretsmanager-rds | `TestCorrections/KW-129` |
| KW-132 | M10, not released | Resources of different types with one name do not share a copy of their security group | aws/wordpress | `TestCorrections/KW-132` |
| KW-133 | M10, not released | A security group that is in no subnet stays in its VPC | aws/elasticache-redis, aws/elasticache-replication | `TestCorrections/KW-133` |
| KW-151 | M10, not released | Entries of the annotations whose names become one node are joined | none | `TestCorrections/KW-151` |
| KW-157 | M10, not released | Var., local., data. and module. inside a longer name are no references | none | `TestCorrections/KW-157` |
| KW-171 | M10, not released | An unknown variable does not get the value of another module | none | `TestCorrections/KW-171` |
| KW-194 | M10, not released | A zone or region that could not be resolved does not name a box | none | `TestCorrections/KW-194` |
| KW-15 | M10, not released | Data sources are found by their whole name, in modules and with a count too | none | `TestCorrections/KW-15` |
| KW-22 | M10, not released | A count goes to the resource it is of, in modules too, and to no other of its type | none | `TestCorrections/KW-22` |
| KW-29 | M10, not released | Each Azure subnet has its own box for a zone | azure/azure-appgw-lb | `TestCorrections/KW-29` |
| KW-37 | M10, not released | --annotate is added to the terravision.yml in the source folder, and does not replace it | none | `TestAnnotationFilesOfTheSource` |
| KW-41 | M10, not released | Only files named terravision.yml or gocasso.yml in the source folder itself are annotation files | none | `TestAnnotationFilesOfTheSource` |
| KW-90 | M10, not released | A network known only by its id gets no made-up address range | none | `TestCorrections/KW-90` |
| KW-91 | M10, not released | A resource found through a data source is in all its subnets | none | `TestCorrections/KW-91` |
| KW-140 | M10, not released | An Azure machine whose zone is not known yet stays in its subnet, not in a box zoneTrue | none | `TestCorrections/KW-140` |
| KW-142 | M10, not released | Google Cloud boxes are named after a region or zone that is known | none | `TestCorrections/KW-142` |
| KW-156 | M10, not released | Numbers, lists and blocks without references stay what they are, and do not become text | none | `TestCorrections/KW-156` |
| KW-183 | M10, not released | A line of terraform graph is about the resource it names, not one whose name contains it | none | `TestCorrections/KW-183` |
| KW-195 | M10, not released | A node lists each of its targets once | aws/wordpress | `TestCorrections/KW-195` |
| KW-196 | M10, not released | An EKS cluster of the plan is drawn once, without a made-up service next to it | none | `TestCorrections/KW-196` |
| KW-42 | M10, not released | A section of the annotations that does not exist, and a malformed flow, give a warning | none | `TestUnknownSectionOfAnnotations` |
| KW-48 | M10, not released | A graph file that validate finds errors in is not drawn | none | `TestCorrectionsOfFiles` |
| KW-49 | M10, not released | Every target of a link is a node of the graph | aws/agentcore, aws/bastion, aws/eks-basic, azure/azure-appgw-lb | `TestCorrections/KW-49` |
| KW-73 | M10, not released | Downloaded modules are kept by version, and fetched again after a day if they can change | none | `TestExactCache` |
| KW-93 | M10, not released | A type is exempt from forced directions only if an automatic annotation is about it | none | `TestCorrections/KW-93` |
| KW-106 | M10, not released | An instance of a for_each does not become a numbered copy ~1 | aws/agentcore, aws/nested-modules, gcp/gcp-three-tier-webapp, gcp/gcp-us10-lb-http, gcp/gcp-us2-igm | `TestCorrections/KW-106` |
| KW-112 | M10, not released | A ~ in a for_each key is no copy number, and does not end the run | none | `TestCorrections/KW-112` |
| KW-121 | M10, not released | An EKS cluster with auto mode switched off is not drawn as one in auto mode | none | `TestCorrections/KW-121` |
| KW-147 | M10, not released | A node that annotations remove takes the links to it along, and a pattern links no node to itself | none | `TestCorrections/KW-147` |
| KW-166 | M10, not released | A splat over the ids of a module's output does not end the run | none | `TestCorrections/KW-166` |
| KW-198 | M10, not released | The agent platforms of Azure and Google Cloud are drawn as one system, as that of AWS is | none | `TestCorrections/KW-198` |
| KW-16 | M10, not released | A data source does not lend its links to a resource of the same type and name | none | `TestCorrections/KW-16` |
| KW-69 | M10, not released | Files named with --varfile win over terraform.tfvars, and those of modules do not count | none | `TestVariableFileOrder` |
| KW-75 | M10, not released | The provider is the one of most planned instances, for the base graph and for the rules | none | `TestProviderOfThePlan` |
| KW-84 | M10, not released | The direction of a link depends on the types, not on names that contain one | none | `TestCorrections/KW-84` |
| KW-96 | M10, not released | Resources without attributes are merged too, and a merged node keeps the links it has | none | `TestCorrections/KW-96` |
| KW-105 | M10, not released | Copies are as many as the different subnets named, and the attribute that names most decides | none | `TestCorrections/KW-105` |
| KW-107 | M10, not released | A count that the source gives by an expression is the one of the plan, and an unknown one makes no copies | none | `TestCorrections/KW-107` |
| KW-109 | M10, not released | A resource with a count of zero for now is drawn, and copies are dealt out over its subnets | none | `TestCorrections/KW-109` |
| KW-111 | M10, not released | A link to one instance is to that one, not to three more (with KW-197) | none | `TestCorrections/KW-111` |
| KW-113 | M10, not released | Subnets, security groups and shared services are told by their type, in modules too | none | `TestCorrections/KW-113` |
| KW-122 | M10, not released | Karpenter goes with every node group, not only the first | none | `TestCorrections/KW-122` |
| KW-124 | M10, not released | Links and boxes of a load balancer are moved once, in modules too, and its callers keep their arrows | none | `TestCorrections/KW-124` |
| KW-130 | M10, not released | A network load balancer is in the subnets of its subnet_mapping, and no resource gets the subnets of another | none | `TestCorrections/KW-130` |
| KW-131 | M10, not released | Networks in modules and buckets with the default provider are in the box of their region | none | `TestCorrections/KW-131` |
| KW-136 | M10, not released | An Azure resource gets the attributes and references of its own block | none | `TestCorrections/KW-136` |
| KW-139 | M10, not released | A grant that is repeated gives one label | none | `TestLabelsOfRepeatedGrants` |
| KW-141 | M10, not released | Instance groups with the same base name or similar zones do not share machines or boxes | none | `TestCorrections/KW-141` |
| KW-143 | M10, not released | A resource leaves a box only for another, and rules make up no nodes | none | `TestCorrections/KW-143` |
| KW-145 | M10, not released | Rules link existing nodes only, and all of what an intermediate node leads to | none | `TestCorrections/KW-145` |
| KW-148 | M10, not released | Labels in the annotations are added to those of a node, and targets without one are none | none | `TestLabelsAreAdded` |
| KW-149 | M10, not released | Annotations can add nodes as a list, and do not end the run | none | `TestCorrections/KW-149` |
| KW-155 | M10, not released | An AgentCore runtime can call one that comes later in the file | none | `TestRuntimesInAnyOrder` |
| KW-162 | M10, not released | A count goes to the instances of the resource, and not to those of a module with the same name | none | `TestCorrections/KW-162` |
| KW-169 | M10, not released | An attribute from a data source has the value of the plan (with KW-197) | none | `TestCorrections/KW-169` |
| KW-185 | M10, not released | Module addresses are read as Terraform reads them: ref anywhere, git:: before the ending, signed archives | none | `TestExactAddresses` |
| KW-186 | M10, not released | A registry module without a version is the latest release, and 5.48 is 5.48.0 | none | `TestReleases` |
| KW-188 | M10, not released | With several sources, each has its modules | none | `TestModulesOfAllSources` |
| KW-189 | M10, not released | Code with variable blocks is not read as a file with values | none | `TestCodeIsNoVariableFile` |
| KW-190 | M10, not released | .tf.json and .tofu files are read, and override files override | none | `TestAllKindsOfFiles` |
| KW-191 | M10, not released | A module in a module is found where terraform init put it | none | `TestModulePaths` |
| KW-197 | M10, not released | Links come from the references in the plan and the syntax of the source, not from a search in text | aws/bastion, aws/eks-self-managed, aws/eventbridge-lambda, aws/module-sources, aws/nested-modules, aws/static-website, aws/wordpress | `TestCorrections/KW-197` |
| KW-199 | M10, not released | A resource in several security groups is in the box of each | aws/wordpress | `TestCorrections/KW-199` |
| KW-200 | M10, not released | A label in the annotations goes on the arrow there is, and disconnect removes it whichever way it points | none | `TestCorrections/KW-200` |
| KW-201 | M10, not released | Patterns work for targets in the annotations too, and what matches nothing, or everything, is said | none | `TestCorrections/KW-201` |
| KW-202 | M10, not released | A resource that gets its subnets from a variable or an output has a copy in each, as one that names them | none | `TestCorrections/KW-202` |
| KW-203 | M10, not released | An event source mapping never stays as a node, whatever the source is | none | `TestCorrections/KW-203` |
| KW-204 | M10, not released | The made-up logging sink is not put into a group of machines | none | `TestCorrections/KW-204` |
| KW-205 | M10, not released | Nothing is placed in a subnet that the plan deletes | none | `TestCorrections/KW-205` |
| KW-206 | M10, not released | The list of services has the names of the exported graph | none | `TestServicesHaveExportedNames` |
| KW-03 | M10, not released | An arrow goes from what depends to what it depends on | 28 cases, see corrections.md | `TestCorrections/KW-03` |
| KW-05 | M10, not released | Each resource has a node of its own, which takes in only its own parts | 24 cases, see corrections.md | `TestCorrections/KW-05` |
| KW-06 | M10, not released | A keyword links only resources in the same module or network | aws/nested-modules, aws/wordpress | `TestCorrections/KW-06` |
| KW-07 | M10, not released | Resources that are made up are marked, and are not in the export | 25 cases, see corrections.md | `TestCorrections/KW-07` |
| KW-09 | M10, not released | Compute goes to the NAT gateways of its own network in the simplified view | none | `TestSimplifiedGatewaysOfTheNetwork` |
| KW-30 | M10, not released | Each Google load balancer has a box of its own | none | `TestCorrections/KW-30` |
| KW-33 | M10, not released | Rules apply to types that an earlier step added too, such as a made-up customer gateway | none | `TestCorrections/KW-33` |
| KW-92 | M10, not released | A subnet is in the network that it names, not in all with the same range | none | `TestCorrections/KW-92` |
| KW-100 | M10, not released | What has an arrow to a box does not count as inside it when many resources of a type get a box | none | `TestCorrections/KW-100` |
| KW-101 | M10, not released | Of two groups in the annotations that name one member, the first keeps it | none | `TestCorrections/KW-101` |
| KW-102 | M10, not released | The simplified view keeps the instances of a module apart, leaves no empty boxes, sums up shared services for every provider, and does not link what points at a network to all in it | none | `TestSimplifiedStructure` |
| KW-103 | M10, not released | A label with a count is no wider than its card in the simplified view | none | `TestSimplifiedLabelsFit` |
| KW-104 | M10, not released | Lists in the export are in the order of the names in it | aws/wordpress, gcp/gcp-three-tier-webapp | `TestCorrections/KW-104` |
| KW-127 | M10, not released | A network keeps what it holds in a module with aws_subnet in its name | none | `TestCorrections/KW-127` |
| KW-128 | M10, not released | Copies of a regional NAT gateway are numbered without gaps | none | `TestCorrections/KW-128` |
| KW-134 | M10, not released | Only a queue counts as the queue of a policy | none | `TestCorrections/KW-134` |
| KW-152 | M10, not released | The first copy of a resource is the one with the lowest number | none | `TestFirstCopyByNumber` |
| KW-154 | M10, not released | An arrow without a label in the annotations gives no warning about its label | none | `TestNoWarningWithoutALabel` |
| KW-163 | M10, not released | A policy makes up no log group, and an empty one does not end the run | none | `TestCorrections/KW-163` |
| KW-178 | M10, not released | The provider is read from the type of a resource, not from its name | none | `TestProviderByType` |
| KW-181 | M10, not released | A for_each key with a quote is in a name once | none | `TestCorrections/KW-181` |
| KW-182 | M10, not released | A resource that is not in the output of terraform graph has no links, and not those of one with the same name | none | `TestCorrections/KW-182` |
| KW-184 | M10, not released | Plan and code belong together if any resource type is in both | none | `TestAnyResourceShowsTheProject` |
| KW-207 | M10, not released | A node is in one box: the innermost, or the one around all those that it is in | aws/elasticache-redis, aws/wordpress, azure/azure-aks, gcp/gcp-us10-lb-http, gcp/gcp-us4-gke | `TestCorrections/KW-207` |
| KW-208 | M10, not released | An automatic annotation puts nothing into a box, such as a registry into a cluster | gcp/gcp-us4-gke | `TestCorrections/KW-208` |
| KW-209 | M10, not released | A link to a resource that is drawn in copies goes to all of them, not to the second alone | aws/elasticache-redis, aws/elasticache-replication | `TestCorrections/KW-209` |
| KW-210 | M10, not released | A resource in a module is in the box of its security group too (with KW-197) | aws/module-sources, aws/nested-modules, aws/wordpress | `TestCorrections/KW-210` |
| KW-211 | M10, not released | A source is told apart as Terraform does it, so a Git repository can be on any host, and no path or URL goes to the public registry | none | `TestClassify` |
| KW-213 | M10, not released | The simplified view joins links only through what a resource works through, not through a route table or a policy that two of them are in | none of the full graphs; simplified: aws/nested-modules, azure/azure-appgw-lb, azure/azure-vm-vmss | `TestSimplifiedPassages`, `TestNoLinkIsMadeUp` |
| KW-214 | M10, not released | The simplified view links compute only to the NAT gateways that the routes of its subnet lead to, where the plan says so | none of the full graphs; simplified: aws/bastion | `TestCorrections/KW-214`, `TestNATLinksFollowTheRoutes`, `TestRoutes` |
| KW-215 | M10, not released | The simplified view links compute in a public subnet to the internet gateway, also if its network has a NAT gateway | none of the full graphs; simplified: aws/bastion | `TestCorrections/KW-215`, `TestInternetRoutes`, `TestSimplifiedPublicMachines` |
| KW-39 | M10, not released | An annotation file of an unknown format version is not used, as the warning says | none | `TestVersionAndTextsOfAnnotationFiles` |
| KW-123 | M10, not released | An AgentCore gateway or runtime has a label, whatever words are in its name | none | `TestLabelsOfAgentCore` |
| KW-153 | M10, not released | Titles and labels in the annotations stay as they are written when files are joined | none | `TestMergeKeepsTexts` |

## 16. Maintaining this register

- An entry is added whenever a parity test is loosened, and whenever a new fixture shows the reference to be wrong.
- Each entry that changes a golden expectation names the fixtures and the comparison layers affected (Part 7, section 6).
- "Parity, then fix" entries are closed by a pull request that carries before-and-after renders.
- The changelog's "diagram changes" heading is generated from entries closed in that release.
- IDs are never reused or renumbered. New entries continue from KW-216.

## 17. Entries found while porting

Mistakes that the port of the enrichment steps reproduces and that had no entry (KW-81 to KW-180). Each is marked `// Upstream quirk:` in the code. Evidence for all: the Python at the place given, v0.60.0, which was read; and the differential tests of the step's package, in which the Go code gives the same result. Whether a golden encodes them was not checked one by one. Priorities and dispositions are proposals of the porting agents, not yet reviewed.

Lines are as of 2026-12-23.

### References and matching

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-81 | P0 | <a id="kw-81"></a>**An index anywhere switches the match.** One `count` index in the text of an attribute switches every reference in it to the opposite substring test; references without an index are then only found if that finds nothing. `[count.index]` is dropped, so such a reference matches all instances | `internal/enrich/steps/relations/relations.go:278` | `_find_matching_resources`, `modules/graphmaker.py:538` | By design (parsed references) | corrected by default, [fixture](testdata/corrections/KW-81) |
| KW-82 | P1 | <a id="kw-82"></a>An attribute's *name* is searched like its value, so a tag named after a resource links to it. M10: narrower than this says. Step 2 turns every attribute into one text, so only names at the top level are seen as names, and those are never addresses. A tag named after a resource does link to it, but as part of the text of `tags` | `internal/enrich/steps/relations/relations.go:169` | `check_relationship`, `modules/graphmaker.py:979` | Fix | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-83 | P2 | <a id="kw-83"></a>A list directly inside a list is searched as one text, and empty values are not searched at all | `internal/enrich/steps/relations/relations.go:132` | `dict_generator`, `modules/graphmaker.py:2245` | By design | corrected by default, with KW-197 |
| KW-84 | P1 | <a id="kw-84"></a>Exempt and forced types compare as prefixes or substrings: `aws_security_group_rule` is skipped with `aws_security_group`; a forced direction applies when its entry occurs anywhere in the text | `internal/enrich/steps/relations/relations.go:107`, `internal/enrich/steps/relations/relations.go:359` | `_should_skip_node`, `modules/graphmaker.py:1195`; `_should_reverse_arrow`, `modules/graphmaker.py:624` | By design (exact types) | corrected by default, [fixture](testdata/corrections/KW-84): directions of links. That rules of security groups are not searched for references stays, as nothing shows them |
| KW-85 | P2 | <a id="kw-85"></a>Whether a node that refers to itself and to others links to itself depends on which match comes first, which is the hash seed's choice | `internal/enrich/steps/relations/relations.go:183`, `internal/enrich/steps/relations/relations.go:376` | `_add_connection_pair`, `modules/graphmaker.py:945` | Fix (never link a node to itself) | corrected by default, with KW-197 |
| KW-86 | P1 | <a id="kw-86"></a>Instances are told apart by a name without any key, module keys included, and by all attributes of the source, not only the one with the reference; a dropped link is only reported as text | `internal/enrich/steps/relations/instances.go:16`, `internal/enrich/steps/relations/instances.go:71` | `_disambiguate_instances`, `modules/graphmaker.py:879`; `_identify_instance`, `modules/graphmaker.py:752` | By design (parsed addresses) | corrected by default in part, with KW-197: the instance comes from the index of the reference, and only if that cannot be told from the values |
| KW-87 | P1 | <a id="kw-87"></a>The prefixes in the pattern for direct references are joined without parentheses, so all but the last must be a whole type; for Azure only `azapi_` resources match | `internal/enrich/steps/relations/modules.go:51` | `scan_module_relationships`, `modules/graphmaker.py:1042` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-88 | P1 | <a id="kw-88"></a>A module output is resolved to resources by substring in *all* modules, and files of modules nested below a module's folder count as its own | `internal/enrich/steps/relations/modules.go:168`, `internal/enrich/steps/relations/modules.go:251` | `resolve_module_output_to_resources`, `modules/graphmaker.py:1154`; `output_file_matches_module`, `modules/helpers.py:42` | By design | corrected by default, [fixture](testdata/corrections/KW-88) |
| KW-89 | P0 | <a id="kw-89"></a>An edge to an unknown object of `terraform graph` has an empty name, which is a prefix of everything, so it links every node; other data-source links compare by prefix too | `internal/enrich/steps/relations/datasources.go:221` | `_create_data_source_edges`, `modules/graphmaker.py:1408` | By design | corrected by default, [fixture](testdata/corrections/KW-89) |
| KW-90 | P1 | <a id="kw-90"></a>A VPC that only a data source names gets an invented address range: the first subnet's, eight bits shorter | `internal/enrich/steps/relations/datasources.go:308` | `_synthesize_vpc_from_data_sources`, `modules/graphmaker.py:1496` | Fix (show no range) | corrected by default, [fixture](testdata/corrections/KW-90) |
| KW-91 | P1 | <a id="kw-91"></a>A resource that refers to several subnets through a data source is placed in the first only | `internal/enrich/steps/relations/datasources.go:370` | `_place_data_sources_in_subnets`, `modules/graphmaker.py:1580` | Fix | corrected by default, [fixture](testdata/corrections/KW-91) |
| KW-92 | P2 | <a id="kw-92"></a>Subnets are matched with VPCs per top-level module, so all modules nested in one count as the same | `internal/enrich/steps/relations/cidr.go:18` | `add_vpc_implied_relations`, `modules/tfwrapper.py:870` | By design | corrected by default, [fixture](testdata/corrections/KW-92), [fresh](testdata/corrections/KW-92.fresh). By the id of the network in the plan or, if that is not known yet, by the reference |

### Graph semantics

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-93 | P1 | <a id="kw-93"></a>A type is exempt from direction changes if it occurs anywhere in the text of the automatic annotations, as part of a longer type or as a target too | `internal/enrich/steps/relations/direction.go:49` | `reverse_relations`, `modules/graphmaker.py:434` | Fix | corrected by default, [fixture](testdata/corrections/KW-93) |
| KW-94 | P0 | <a id="kw-94"></a>**Anything with `null_resource` in its address is deleted**, module names and keys included, and links to it are left dangling | `internal/enrich/steps/shaping/consolidate.go:33` | `consolidate_nodes`, `modules/graphmaker.py:1732` | Fix (test the type) | corrected by default, [fixture](testdata/corrections/KW-94) |
| KW-95 | P0 | <a id="kw-95"></a>A merged node has the attributes of all its parts in one dict, the last winning, `count` and `for_each` included; an instance contributes its own attributes only if the block has none | `internal/enrich/steps/shaping/consolidate.go:79`, `internal/enrich/steps/shaping/consolidate.go:113` | `consolidate_nodes`, `modules/graphmaker.py:1732` | Fix (with KW-05) | corrected by default, with KW-05 |
| KW-96 | P1 | <a id="kw-96"></a>A resource without metadata is not merged and its links are not redirected; a node that already has the merged name loses its links; a node whose name is part of the merged name loses the link to it | `internal/enrich/steps/shaping/consolidate.go:61`, `internal/enrich/steps/shaping/consolidate.go:96`, `internal/enrich/steps/shaping/consolidate.go:167` | `consolidate_nodes`, `modules/graphmaker.py:1732` | Fix | corrected by default, [fixture](testdata/corrections/KW-96) |
| KW-97 | P2 | <a id="kw-97"></a>`resource_name_map` only remembers the last resource merged into a node | `internal/enrich/steps/shaping/consolidate.go:136` | `consolidate_nodes`, `modules/graphmaker.py:1732` | Fix | wontfix: no observable effect. Only the debug dump has the map; no step, export or drawing reads it |
| KW-98 | P0 | <a id="kw-98"></a>**Nodes and links are renamed to a variant independently**, from different metadata: a link can keep a name that no node has any more, or get one that none ever had | `internal/enrich/steps/shaping/variants.go:18` | `handle_variants`, `modules/graphmaker.py:1831` | By design (the drawn type is a property of the node) | corrected by default, [fixture](testdata/corrections/KW-98) |
| KW-99 | P1 | <a id="kw-99"></a>Between two modules' resources links are not renamed at all (both types read as `module`); a renamed link into a module gets the module's name; the exception for shared services only works for AWS | `internal/enrich/steps/shaping/variants.go:173`, `internal/enrich/steps/shaping/variants.go:191`, `internal/enrich/steps/shaping/variants.go:197` | `handle_variants`, `modules/graphmaker.py:1831` | By design | corrected by default, with KW-28 and KW-98, [fixture](testdata/corrections/KW-28.modules) |
| KW-100 | P2 | <a id="kw-100"></a>A node that still points at a box counts as inside it when repeated types are boxed | `internal/enrich/steps/shaping/repeated.go:13` | `group_repeated_types`, `modules/graphmaker.py:2122` | Fix | corrected by default, [fixture](testdata/corrections/KW-100) |
| KW-101 | P1 | <a id="kw-101"></a>Annotation groups: a member in two boxes, one of them around the group, stays in both; of two groups with one member the later takes it | `internal/enrich/steps/shaping/annotated.go:171` | `place_annotation_groups`, `modules/graphmaker.py:2144` | Decide with KW-40 | corrected by default, [fixture](testdata/corrections/KW-101): the first group keeps the member, and a warning names both. A member of a group in another group is in the inner one (KW-207) |
| KW-102 | P1 | <a id="kw-102"></a>`--simplified`: instances in all instances of a module merge under an address that does not exist; whatever lists an internet gateway counts as a network; an emptied box can stay; shared services are only collapsed for AWS; what points at a network, such as a private DNS zone, is linked to everything in it | `internal/enrich/steps/shaping/simplify.go:89`, `internal/enrich/steps/shaping/simplify.go:246`, `internal/enrich/steps/shaping/simplify.go:512`, `internal/enrich/steps/shaping/simplify.go:681` | `simplify_graphdict`, `modules/graphmaker.py:2932` | Fix (with reduced-detail views, M9.9) | corrected by default, `TestSimplifiedStructure` |
| KW-103 | P2 | <a id="kw-103"></a>The count after a simplified label is not part of the wrapping, so the line can be wider than the card | `internal/enrich/steps/shaping/label.go:102` | `_fit_to_card`, `modules/helpers.py:1005` | Fix | corrected by default, `TestSimplifiedLabelsFit` |
| KW-213 | P1 | <a id="kw-213"></a>`--simplified` joins links through every node that it removes. Things that are only in the same table or policy get a link: an S3 gateway endpoint points at the NAT gateway that another route of its route table leads to, two buckets in one policy at each other, and users at the internet through the address of a load balancer. Found by looking at `aws/nested-modules`; the last two by an invariant over all inputs | `internal/enrich/steps/shaping/simplify.go:516` | `simplify_graphdict`, `modules/graphmaker.py:2932` | Fix | corrected by default: [which nodes let links through](docs/guide/shape/detail.md#links-through-what-is-left-out). `TestSimplifiedPassages`, `TestNoLinkIsMadeUp` |
| KW-214 | P1 | <a id="kw-214"></a>`--simplified` links compute to NAT gateways that it does not use: a bastion in a public subnet points at them, and a machine in one zone at the gateways of all. KW-09 only leaves out those of other networks | `internal/enrich/steps/shaping/simplify.go:363` | `simplify_graphdict`, `modules/graphmaker.py:3077` | Fix | corrected by default, [fixture](testdata/corrections/KW-214): the [route table of the subnet](docs/guide/shape/detail.md#nat-gateways) decides. If it cannot be told from the input, the links stay as with KW-09. `TestRoutes`, `TestNATLinksFollowTheRoutes`. Only AWS: Azure and Google Cloud have no such links |
| KW-215 | P1 | <a id="kw-215"></a>`--simplified` links compute to the internet gateway only in a network without a NAT gateway. So one for the private subnets takes the arrow from a machine in a public subnet; TerraVision gives it a false one to the NAT gateway instead, and KW-214 alone left it with none. Found while verifying KW-214 | `internal/enrich/steps/shaping/simplify.go:287` | `_internet_gateway_links`, `modules/graphmaker.py:3119` | Fix | corrected by default, [fixture](testdata/corrections/KW-215): the [route table of the subnet](docs/guide/shape/detail.md#nat-gateways) has to lead to the internet gateway, and to no NAT gateway. Only AWS |
| KW-104 | P2 | <a id="kw-104"></a>Two lists in an export can be unsorted, because types are renamed to `tv_...` after sorting | `internal/enrich/step.go:329`, `internal/graph/file.go:236` | `innermost_listings`, `modules/graphmaker.py:3289` | Fix | corrected by default, [fixture](testdata/corrections/KW-104) |

### Instances and placement

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-105 | P1 | <a id="kw-105"></a>Triggers for copies: the same resource named twice counts twice, over all modules; the first trigger attribute decides, not the largest | `internal/enrich/steps/expand/counts.go:179`, `internal/enrich/steps/expand/counts.go:347` | `_count_references`, `modules/graphmaker.py:48`; `_check_instance_for_multi_refs`, `modules/graphmaker.py:148` | Fix | corrected by default, [fixture](testdata/corrections/KW-105) |
| KW-106 | P1 | <a id="kw-106"></a>`for_each` and `target_size` select a node for copying but do not count, so it becomes a single copy, `~1` | `internal/enrich/steps/expand/multiple.go:68` | `_get_instance_count`, `modules/graphmaker.py:2574` | Fix | corrected by default, [fixture](testdata/corrections/KW-106) |
| KW-107 | P1 | <a id="kw-107"></a>A count that is unknown, or an expression, reads as 1; a parent with `for_each` or a textual count has none, while `max_capacity = 0` does count | `internal/enrich/steps/expand/needs.go:105`, `internal/enrich/steps/expand/python.go:32` | `_parse_count_value`, `modules/graphmaker.py:2555`; `any_parent_has_count`, `modules/helpers.py:2131` | By design (typed counts) | corrected by default, [fixture](testdata/corrections/KW-107), [unknown](testdata/corrections/KW-107.unknown) |
| KW-108 | P0 | <a id="kw-108"></a>**A parent without metadata ends the whole run** with a `KeyError`, for a question whose answer is never used; parents are found by prefix, so an unrelated resource can cause it. M10: reached when a resource without attributes, such as one the plan deletes, links to an instance of a counted resource | `internal/enrich/steps/expand/needs.go:16`, `internal/enrich/steps/expand/needs.go:101` | `needs_multiple`, `modules/graphmaker.py:1942`; `any_parent_has_count`, `modules/helpers.py:2131` | By design | corrected by default, [fixture](testdata/corrections/KW-108) |
| KW-109 | P1 | <a id="kw-109"></a>A resource whose planned count is zero disappears; a subnet beyond the number of copies gets all of them | `internal/enrich/steps/expand/multiple.go:575` | `handle_count_resources`, `modules/graphmaker.py:2592` | Fix | corrected by default, [fixture](testdata/corrections/KW-109), [subnets](testdata/corrections/KW-109.subnets) |
| KW-110 | P0 | <a id="kw-110"></a>Copies are given to parents found by prefix, so the parents of `aws_x.web_admin` also get copies of `aws_x.web`; words in names (`cluster`, `aws_group.shared`) act as filters | `internal/enrich/steps/expand/multiple.go:404` | `add_multiples_to_parents`, `modules/graphmaker.py:2500` | By design | corrected by default, [fixture](testdata/corrections/KW-110) |
| KW-111 | P1 | <a id="kw-111"></a>A node linked to one copy is linked to those numbered up to three more, so of ten copies it gets four | `internal/enrich/steps/expand/multiple.go:486` | `handle_singular_references`, `modules/graphmaker.py:2692` | Fix | corrected by default, [fixture](testdata/corrections/KW-111): with KW-197 |
| KW-112 | P1 | <a id="kw-112"></a>A `~` in a `for_each` key is taken for a copy number; without digits after it the run ends with a `ValueError` | `internal/enrich/steps/expand/multiple.go:489`, `internal/enrich/steps/expand/python.go:79` | `handle_singular_references`, `modules/graphmaker.py:2692` | By design | corrected by default, [fixture](testdata/corrections/KW-112), [key](testdata/corrections/KW-112.key). In a key a "~" is hidden while the steps run, `TestKeysDoNotMatter` |
| KW-113 | P1 | <a id="kw-113"></a>Subnets, security groups and shared services are recognised by text in the name: `_subnet` anywhere, types that start with `aws_security_group`, and no shared service inside a module | `internal/enrich/steps/expand/crosssubnet.go:16`, `internal/enrich/steps/expand/crosssubnet.go:50`, `internal/enrich/steps/expand/multiple.go:60`, `internal/enrich/steps/expand/multiple.go:641` | `cleanup_cross_subnet_connections`, `modules/graphmaker.py:2742`; `create_multiple_resources`, `modules/graphmaker.py:2796` | By design | corrected by default, [fixture](testdata/corrections/KW-113) |
| KW-114 | P0 | <a id="kw-114"></a>**Copies of a security group lose members**: each numbered member replaces what the group's copy held, so of two instances only the last stays in a box, and what is not numbered goes with the original group. M10: for instances the copies are already lost in step 10 (KW-132); this shows for boxes in a group, such as autoscaling groups | `internal/enrich/steps/expand/securitygroups.go:66` | `extend_sg_groups`, `modules/graphmaker.py:2326` | Fix | corrected by default, [fixture](testdata/corrections/KW-114) |
| KW-115 | P1 | <a id="kw-115"></a>Security groups and their parents, subnets and members are matched by prefix, `~1` anywhere in a name starts the copying, and a parent gets a copy of its number even if there is none | `internal/enrich/steps/expand/securitygroups.go:114`, `internal/enrich/steps/expand/securitygroups.go:124`, `internal/enrich/steps/expand/securitygroups.go:164`, `internal/enrich/steps/expand/securitygroups.go:195`, `internal/enrich/steps/expand/securitygroups.go:227` | `extend_sg_groups`, `modules/graphmaker.py:2326` | By design | corrected by default, [fixture](testdata/corrections/KW-115) |
| KW-116 | P1 | <a id="kw-116"></a>A security group is dropped as redundant if any other in the whole graph holds the same, in another network or module too | `internal/enrich/steps/expand/securitygroups.go:258` | `extend_sg_groups`, `modules/graphmaker.py:2326` | Fix | cannot reproduce. Tried: groups of one machine, of several, shared over subnets and networks, with rules only, and two groups filled by annotations. In each, step 10 gives every member its own copy of the group or removes the group before this code sees it |

### Handlers and rules

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-117 | P0 | <a id="kw-117"></a>AWS autoscaling: the services scaled are those of the *first* scaling target, whichever is being looked at | `internal/enrich/steps/handlers/aws/autoscaling.go:16` | `aws_handle_autoscaling`, `modules/resource_handlers_aws.py:91` | Fix | corrected by default, [fixture](testdata/corrections/KW-117) |
| KW-118 | P0 | <a id="kw-118"></a>AWS autoscaling groups: every ECS cluster in the graph is deleted along with a group; a launch template also takes the links of one whose name starts the same. M10: by then ECS resources are merged, so what is deleted is the one implied node `aws_ecs_cluster.ecs` | `internal/enrich/steps/handlers/aws/autoscaling.go:109`, `internal/enrich/steps/handlers/aws/autoscaling.go:112` | `expand_autoscaling_groups_to_subnets`, `modules/resource_handlers_aws.py:687` | Fix | corrected by default, [fixture](testdata/corrections/KW-118) |
| KW-119 | P0 | <a id="kw-119"></a>EFS: every mount target is linked to every file system. M10: file systems are merged into one before, so this shows only with KW-05 | `internal/enrich/steps/handlers/aws/efs.go:13` | `aws_handle_efs`, `modules/resource_handlers_aws.py:248` | Fix (with KW-31) | corrected by default, visible with KW-05 only, [fixture](testdata/corrections/KW-119) |
| KW-120 | P0 | <a id="kw-120"></a>**EKS: node groups, Fargate profiles and Karpenter nodes belong to every cluster**; tags and cluster names match by substring, so cluster `a` gets the node groups of `ab`; a second Karpenter cluster replaces the first's nodes | `internal/enrich/steps/handlers/aws/eks.go:79`, `internal/enrich/steps/handlers/aws/eks.go:189`, `internal/enrich/steps/handlers/aws/eks.go:248`, `internal/enrich/steps/handlers/aws/eks.go:326`, `internal/enrich/steps/handlers/aws/eks.go:408` | `handle_eks_cluster_grouping`, `modules/resource_handlers_aws.py:946`; `link_eks_control_plane_to_nodes`, `modules/resource_handlers_aws.py:1098`; `link_node_groups_to_worker_nodes`, `modules/resource_handlers_aws.py:1247` | Fix | corrected by default, [fixture](testdata/corrections/KW-120) |
| KW-121 | P1 | <a id="kw-121"></a>EKS auto mode: only the first such cluster is handled, and `node_pools` decides alone even when `enabled` is false | `internal/enrich/steps/handlers/aws/eks.go:32`, `internal/enrich/steps/handlers/aws/eks.go:112` | `is_eks_auto_mode`, `modules/resource_handlers_aws.py:790`; `expand_eks_auto_mode_clusters`, `modules/resource_handlers_aws.py:867` | Fix | corrected by default, [fixture](testdata/corrections/KW-121), [two](testdata/corrections/KW-121.two): `enabled = false` counts, and every cluster in auto mode is drawn as one |
| KW-122 | P1 | <a id="kw-122"></a>Karpenter's Helm release: only the first node group gets copies and the other unnumbered ones are deleted | `internal/enrich/steps/handlers/aws/helm.go:36` | `_handle_karpenter_release`, `modules/resource_handlers_aws.py:1457` | Fix | corrected by default, [fixture](testdata/corrections/KW-122) |
| KW-123 | P1 | <a id="kw-123"></a>A module or resource name that contains `empty` or `random` gives a blank label | `internal/enrich/steps/handlers/aws/label.go:21`, `internal/scene/label/label.go:350` | `pretty_name`, `modules/helpers.py:1309` | Fix | corrected by default: in drawing by `TestNamesAreNoTypes`, and in the label that an AgentCore gateway or runtime gets by `TestLabelsOfAgentCore`. `--correction KW-123=off` switches the second, `--compat terravision` both |
| KW-124 | P1 | <a id="kw-124"></a>Load balancers: box and callers are updated once per link, so not at all for one without links and several times for others; the count only rises from one already set; types in modules read as `module` | `internal/enrich/steps/handlers/aws/loadbalancers.go:18`, `internal/enrich/steps/handlers/aws/loadbalancers.go:21`, `internal/enrich/steps/handlers/aws/loadbalancers.go:23` | `aws_handle_lb`, `modules/resource_handlers_aws.py:521` | Fix | corrected by default, [fixture](testdata/corrections/KW-124): the links, boxes and callers. The count that only rises was that of the one node for all balancers, which there is no more (KW-05) |
| KW-125 | P0 | <a id="kw-125"></a>One ECS service with a target group is enough to link *every* load balancer to *every* ECS service. M10: balancers and services are merged into one node each before, so this shows only with KW-05 | `internal/enrich/steps/handlers/aws/match.go:200` | `link_lb_to_ecs_services`, `modules/resource_handlers_aws.py:1751` | Fix | corrected by default, visible with KW-05 only, [fixture](testdata/corrections/KW-125) |
| KW-126 | P0 | <a id="kw-126"></a>Of two repositories the user declared, the first is dropped as if it were a placeholder | `internal/enrich/steps/handlers/aws/match.go:356` | `_dedupe_placeholder_nodes`, `modules/resource_handlers_aws.py:1867` | Fix | corrected by default, [fixture](testdata/corrections/KW-126) |
| KW-127 | P1 | <a id="kw-127"></a>Any address with `aws_vpc` in it, endpoints included, counts as a VPC when references to consolidated subnets are removed, and an ordinary subnet counts as consolidated | `internal/enrich/steps/handlers/aws/match.go:410` | `_remove_consolidated_subnet_refs`, `modules/resource_handlers_aws.py:2445` | By design | corrected by default, [fixture](testdata/corrections/KW-127) |
| KW-128 | P2 | <a id="kw-128"></a>NAT gateway copies are numbered by the place of the zone in the address list, so numbers are missing | `internal/enrich/steps/handlers/aws/nat.go:108` | `place_regional_nat_gateways`, `modules/resource_handlers_aws.py:1661` | Fix | corrected by default, [fixture](testdata/corrections/KW-128) |
| KW-129 | P1 | <a id="kw-129"></a>A value that is really `true`, or the number 1, reads as "known after apply"; an unknown `multi_az` reads as true | `internal/build/build.go:229`, `internal/enrich/steps/handlers/aws/databases.go:34`, `internal/enrich/steps/handlers/aws/placement.go:39` | `place_databases`, `modules/resource_handlers_aws.py:1955` | By design (unknown is a type) | corrected by default, [fixture](testdata/corrections/KW-129) |
| KW-130 | P1 | <a id="kw-130"></a>Placement: `subnet_mapping` is never looked at, ids in lists must start with `subnet-`, and missing attributes are borrowed from what may be another resource | `internal/enrich/steps/handlers/aws/placement.go:125`, `internal/enrich/steps/handlers/aws/placement.go:178`, `internal/enrich/steps/handlers/aws/placement.go:271`, `internal/enrich/steps/handlers/aws/placement.go:363` | `place_resources_in_subnets`, `modules/resource_handlers_aws.py:2116` | Fix | corrected by default, [fixture](testdata/corrections/KW-130) |
| KW-131 | P1 | <a id="kw-131"></a>Regions: VPCs in modules are left out, a bucket without a provider argument has no region, and a bucket reference can lose its name to a longer one | `internal/enrich/steps/handlers/aws/regions.go:127`, `internal/enrich/steps/handlers/aws/regions.go:179`, `internal/enrich/steps/handlers/aws/regions.go:263` | `aws_handle_vpc_region_grouping`, `modules/resource_handlers_aws.py:2645`; `aws_handle_s3_cross_region_grouping`, `modules/resource_handlers_aws.py:2682` | Fix | corrected by default, [fixture](testdata/corrections/KW-131), [buckets](testdata/corrections/KW-131.buckets) |
| KW-132 | P0 | <a id="kw-132"></a>**Security group copies are named after the target's last name part only**, so targets of different types with one name share a copy that holds only the last; a numbered copy replaces another target's | `internal/enrich/steps/handlers/aws/securitygroups.go:136`, `internal/enrich/steps/handlers/aws/securitygroups.go:140` | `handle_sg_relationships`, `modules/resource_handlers_aws.py:331` | Fix | corrected by default, [fixture](testdata/corrections/KW-132) |
| KW-133 | P0 | <a id="kw-133"></a>A security group in no subnet is removed, and what it protects is then in no box; an indirect rule can be read from a node with a longer name; two groups that only hold each other stay, empty; copied connections use names that are not nodes | `internal/enrich/steps/handlers/aws/securitygroups.go:18`, `internal/enrich/steps/handlers/aws/securitygroups.go:193`, `internal/enrich/steps/handlers/aws/securitygroups.go:218` | `handle_indirect_sg_rules`, `modules/resource_handlers_aws.py:298`; `duplicate_sg_connections`, `modules/resource_handlers_aws.py:445`; `aws_handle_sg`, `modules/resource_handlers_aws.py:463` | Fix | corrected by default, [fixture](testdata/corrections/KW-133) |
| KW-134 | P2 | <a id="kw-134"></a>An SQS queue's policy counts as a queue, because its type contains `aws_sqs_queue` | `internal/enrich/steps/handlers/aws/special.go:26` | `link_sqs_queue_policy`, `modules/resource_handlers_aws.py:2500` | By design | corrected by default, [fixture](testdata/corrections/KW-134) |
| KW-135 | P2 | <a id="kw-135"></a>Zone boxes: a zone id gives no copy number and a zone name does; a region that ends in a letter gets one | `internal/enrich/steps/handlers/aws/zones.go:27` | `generate_az_node_name`, `modules/resource_handlers_aws.py:185` | Fix | cannot reproduce. Looked at: the golden cases with zones by id (`aws/nested-modules`) and by name (`aws/wordpress`). The number is not in the label. No region of AWS ends in a letter, so the second half needs one that does not exist |
| KW-136 | P1 | <a id="kw-136"></a>Azure: a resource's source block is found by type and name in any module, else by name alone, whatever the type | `internal/enrich/steps/handlers/azure/lookup.go:51`, `internal/enrich/steps/handlers/azure/lookup.go:155`, `internal/enrich/steps/handlers/azure/lookup.go:244` | `_metadata_of`, `modules/resource_handlers_azure.py:524`; `_source_value`, `modules/resource_handlers_azure.py:694`; `_referenced_nodes`, `modules/resource_handlers_azure.py:716` | By design (joined by address) | corrected by default, [fixture](testdata/corrections/KW-136) |
| KW-137 | P2 | <a id="kw-137"></a>Azure: a module with a key is not matched, only what follows it | `internal/enrich/steps/handlers/azure/lookup.go:148` | `_node_matches`, `modules/resource_handlers_azure.py:541` | By design | corrected by default, with KW-136 |
| KW-138 | P1 | <a id="kw-138"></a>Azure: every type that contains `azurerm_virtual_network` or `azurerm_subnet` counts as a network or subnet, unless the node's *name* contains `association`; scale sets and extensions are placed like machines | `internal/enrich/steps/handlers/azure/network.go:16`, `internal/enrich/steps/handlers/azure/network.go:88`, `internal/enrich/steps/handlers/azure/register.go:79` | `azure_handle_vnet`, `modules/resource_handlers_azure.py:43`; `place_vms_in_subnets`, `modules/resource_handlers_azure.py:594` | By design | corrected by default, with KW-26 and KW-10, [fixture](testdata/corrections/KW-26.azure) |
| KW-139 | P2 | <a id="kw-139"></a>Azure: a permission label is added again for each grant that repeats a link | `internal/enrich/steps/handlers/azure/permissions.go:17` | `azure_handle_permission_links`, `modules/resource_handlers_azure.py:736` | Fix | corrected by default, `TestLabelsOfRepeatedGrants` |
| KW-140 | P1 | <a id="kw-140"></a>Azure zones: an unknown zone gives a box called `zoneTrue`; a zone expression that cannot be evaluated gives each machine its own box; machines in modules or with an index are not placed at all | `internal/enrich/steps/handlers/azure/zones.go:23`, `internal/enrich/steps/handlers/azure/zones.go:112`, `internal/enrich/steps/handlers/azure/zones.go:142`, `internal/enrich/steps/handlers/azure/zones.go:232`, `internal/enrich/steps/handlers/azure/zones.go:236` | `create_vm_zone_containers`, `modules/resource_handlers_azure.py:199`; `create_zone_containers`, `modules/resource_handlers_azure.py:321` | Fix | corrected by default, [fixture](testdata/corrections/KW-140), [module](testdata/corrections/KW-140.module): unknown zones, and scale sets in modules or with an index |
| KW-141 | P1 | <a id="kw-141"></a>GCP instance groups: IAM members of a subnet or template count as one; zone `..._1` is taken for `..._10`; managers with the same `base_instance_name` share their instances across zones; an unknown size makes one instance | `internal/enrich/steps/handlers/gcp/igm.go:50`, `internal/enrich/steps/handlers/gcp/igm.go:126`, `internal/enrich/steps/handlers/gcp/igm.go:130` | `gcp_link_igms_to_subnet_zones`, `modules/resource_handlers_gcp.py:113` | Fix | corrected by default, [fixture](testdata/corrections/KW-141): types, zones and shared machines. A size that nobody knows still gives one machine, which stands for the group |
| KW-142 | P1 | <a id="kw-142"></a>GCP: a zonal cluster's zone names a *region* box, an unknown region gives `True`, and a null zone gives `tv_gcp_zone.None` | `internal/enrich/steps/handlers/gcp/register.go:53`, `internal/enrich/steps/handlers/gcp/register.go:66` | `generate_region_node_name`, `modules/resource_handlers_gcp.py:57`; `generate_zone_node_name`, `modules/resource_handlers_gcp.py:87` | Fix | corrected by default, [fixture](testdata/corrections/KW-142) |
| KW-143 | P1 | <a id="kw-143"></a>Generic operations: a child without a parent gets a box that is in nothing; a resource whose container has no box above leaves it all the same; a source that is not a node becomes one; members of the shared services box are renamed even to nodes that do not exist | `internal/enrich/steps/handlers/boxes.go:103`, `internal/enrich/steps/handlers/boxes.go:182`, `internal/enrich/steps/handlers/intermediate.go:24`, `internal/enrich/steps/handlers/link.go:166` | `insert_intermediate_node`, `modules/resource_transformers.py:974`; `move_to_vpc_parent`, `modules/resource_transformers.py:382`; `link_peers_via_intermediary`, `modules/resource_transformers.py:877`; `group_shared_services`, `modules/resource_transformers.py:503` | Fix | corrected by default, [fixture](testdata/corrections/KW-143): three of the four. A child without a parent still gets a box, on purpose: a zone is worth showing by itself |
| KW-144 | P2 | <a id="kw-144"></a>`link_via_shared_child` takes the box types from the AWS tables, whatever the provider | `internal/enrich/steps/handlers/link.go:23` | `link_via_shared_child`, `modules/resource_transformers.py:686` | Fix | cannot reproduce. Only the entry for CloudFront uses the operation, which is one of AWS |
| KW-145 | P1 | <a id="kw-145"></a>Operations defects of section 6, now with their place in the code: links to a bare type name, only the first target of a transitive link, all-pairs "bidirectional" links | `internal/enrich/steps/handlers/link.go:97`, `internal/enrich/steps/handlers/link.go:122`, `internal/enrich/steps/handlers/link.go:195` | `link_by_metadata_pattern`, `modules/resource_transformers.py:795`; `create_transitive_links`, `modules/resource_transformers.py:827`; `bidirectional_link`, `modules/resource_transformers.py:1052` | Fix | corrected by default, [fixture](testdata/corrections/KW-145), [routes](testdata/corrections/KW-145.routes): missing targets and lost links; the links between all pairs are gone with KW-119 |
| KW-194 | P1 | <a id="kw-194"></a>A zone or region that the source takes from a data source is the text `"UNKNOWN"` after step 2. If the plan has no attributes for the resource, as for a subnet it deletes when a count shrinks, the zone box is called `availability_zone_"UNKNOWN" ` | `internal/enrich/steps/handlers/intermediate.go:20` | `insert_intermediate_node`, `modules/resource_transformers.py:974` | Fix | corrected by default, [fixture](testdata/corrections/KW-194) |
| KW-195 | P1 | <a id="kw-195"></a>A node can list a target twice, such as the second copy of an autoscaling group its security group. The reference's own validator rejects a graph file with that. Found by acceptance testing (#6) | `internal/enrich/step.go:171` | steps 9 to 16, not narrowed down | Fix | corrected by default, [fixture](testdata/corrections/KW-195) |
| KW-196 | P1 | <a id="kw-196"></a>An EKS cluster of the plan is drawn twice: as itself, and as a service `aws_eks_service.eks` that the automatic annotations add and that is in no code. In auto mode the copies of the cluster hang on it, and it stays. Found by acceptance testing (#28) | `internal/enrich/step.go:174` | `add_annotations`, `modules/annotations.py:267` | Fix | corrected by default, [fixture](testdata/corrections/KW-196) |
| KW-198 | P2 | <a id="kw-198"></a>The agent platforms of Azure and Google Cloud are not drawn as one system, as Bedrock AgentCore is: parts point at their owner, there is no box, and some types have no icon. Upstream issue #336; not a mistake but something missing | `internal/enrich/steps/agents/agents.go:29` | none | Fix (M11.9) | corrected by default, [fixture](testdata/corrections/KW-198) and [Google Cloud](testdata/corrections/KW-198.google) |

### Annotations

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-146 | P1 | <a id="kw-146"></a>An automatic annotation from an implied node is added again if it is there already | `internal/enrich/steps/annot/annotations.go:67` | `add_annotations`, `modules/annotations.py:267` | Fix | corrected by default, with KW-195: the second link is gone at the end |
| KW-147 | P1 | <a id="kw-147"></a>A pattern in `connect` can link a node to itself; targets need not exist; a removed node stays in the lists of others and keeps its metadata | `internal/enrich/steps/annot/annotations.go:347` | `modify_nodes`, `modules/annotations.py:489` | Fix | corrected by default, [fixture](testdata/corrections/KW-147); a target that does not exist becomes a node (KW-49) |
| KW-148 | P1 | <a id="kw-148"></a>Edge labels from `connect` replace those a node had, and list targets without a label; labels fan out to other instances of a module | `internal/enrich/steps/annot/annotations.go:200`, `internal/enrich/steps/annot/annotations.go:651` | `modify_metadata`, `modules/annotations.py:602`; `_fan_out_edge_labels_to_numbered_siblings`, `modules/annotations.py:369` | Fix | corrected by default, `TestLabelsAreAdded`, `TestLabelsStayInTheModule` |
| KW-149 | P2 | <a id="kw-149"></a>`add` as a list is accepted at first and then ends the run with a `TypeError` | `internal/enrich/steps/annot/annotations.go:654` | `modify_metadata`, `modules/annotations.py:602` | Fix | corrected by default, [fixture](testdata/corrections/KW-149) |
| KW-150 | P1 | <a id="kw-150"></a>Flow steps: `->` without spaces is an arrow when names are resolved but not when badges are placed; a step without a resource puts its number on the node with an empty name | `internal/enrich/steps/annot/flows.go:44`, `internal/enrich/steps/annot/graphfile.go:270`, `internal/enrich/steps/annot/resolve.go:22` | `compute_flow_step_numbers`, `modules/annotations.py:803`; `resolve_annotation_names`, `modules/annotations.py:687` | Fix | wontfix: no wrong picture. The badge is drawn on Terraform code and on graph files alike; on a graph file there is a warning too many, with the text of TerraVision. A step without a resource is refused (KW-42) |
| KW-151 | P0 | <a id="kw-151"></a>**When two annotated names become one node, only the later entry is kept**, so the first's `connect` and `disconnect` targets are lost without a word; so are targets that are not a list | `internal/enrich/steps/annot/resolve.go:18` | `resolve_annotation_names`, `modules/annotations.py:687` | Fix | corrected by default, [fixture](testdata/corrections/KW-151) |
| KW-152 | P2 | <a id="kw-152"></a>"The first copy" is the first in text order, `~10` before `~2` | `internal/enrich/steps/annot/resolve.go:140` | `_drawn_name`, `modules/annotations.py:744` | By design (KW-20) | corrected by default, `TestFirstCopyByNumber` |
| KW-153 | P2 | <a id="kw-153"></a>Merging annotations passes every string through the renaming of `tv_` types, titles and labels too | `internal/enrich/steps/annot/merge.go:77` | `merge_annotations`, `modules/annotations.py:42` | Fix | corrected by default, `TestMergeKeepsTexts`, `TestVersionAndTextsOfAnnotationFiles`: only names are renamed. It showed for a title or label spelt like a node of a renamed type, such as `tv_aws_fargate.jobs` |
| KW-154 | P2 | <a id="kw-154"></a>An edge label that is empty gives a warning about the empty label | `internal/enrich/steps/annot/graphfile.go:47` | `apply_edge_labels`, `modules/annotations.py:1009` | Fix | corrected by default, `TestNoWarningWithoutALabel` |
| KW-155 | P1 | <a id="kw-155"></a>AgentCore: a runtime that calls another is only linked if that comes earlier in the file; a name shared by a role and a table means both | `internal/enrich/steps/annot/agentcore.go:455`, `internal/enrich/steps/annot/agentcore.go:575` | `inject_agentcore_project`, `modules/agentcore_project.py:317` | Fix | corrected by default, `TestRuntimesInAnyOrder`, `TestARNNamesTheService`. A bare name, without an ARN, can still mean both |

### Source interpreter

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-156 | P0 | <a id="kw-156"></a>**Every attribute becomes text**, numbers, lists and objects in the form of Python's `str()`; everything later matches on that | `internal/enrich/steps/interp/resolve.go:113` | `handle_metadata_vars`, `modules/interpreter.py:174` | By design (no interpreter) | corrected by default, [fixture](testdata/corrections/KW-156). Contained: a value with a reference in it still becomes text |
| KW-157 | P0 | <a id="kw-157"></a>`var.`, `local.`, `data.` and `module.` count anywhere in a text: `mydata.example.com` becomes `my"UNKNOWN"` | `internal/enrich/steps/interp/resolve.go:118` | `handle_metadata_vars`, `modules/interpreter.py:174` | By design | corrected by default, [fixture](testdata/corrections/KW-157) |
| KW-158 | P1 | <a id="kw-158"></a>Inside a module only `aws_` resources are recognised; those of other providers are taken for outputs | `internal/enrich/steps/interp/resolve.go:103` | `handle_metadata_vars`, `modules/interpreter.py:174` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-159 | P1 | <a id="kw-159"></a>A resource's own `module` attribute replaces the name of its module; the result cache ignores the depth it depends on | `internal/enrich/steps/interp/resolve.go:145`, `internal/enrich/steps/interp/resolve.go:232` | `handle_metadata_vars`, `modules/interpreter.py:174`; `find_replace_values`, `modules/interpreter.py:551` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-160 | P2 | <a id="kw-160"></a>`--debug` changes the state it lists | `internal/enrich/steps/interp/resolve.go:58` | `resolve_all_variables`, `modules/interpreter.py:51` | By design | wontfix: no observable effect. The entry goes to `variable_map`, which nothing reads after step 2 |
| KW-161 | P1 | <a id="kw-161"></a>A resource without a source block has no metadata; if none has one, the plan's is kept; an empty type in the source raises | `internal/enrich/steps/interp/metadata.go:15`, `internal/enrich/steps/interp/metadata.go:152` | `find_resource_in_all_resource`, `modules/interpreter.py:836` | By design | corrected by default, with KW-12: such a resource has the attributes of the plan |
| KW-162 | P1 | <a id="kw-162"></a>Instances are found by substring, so `module.a.x.y[0]` and `x.y[0]` are instances of `x.y` | `internal/enrich/steps/interp/metadata.go:352` | `handle_numbered_nodes`, `modules/interpreter.py:777` | By design | corrected by default, [fixture](testdata/corrections/KW-162) |
| KW-163 | P2 | <a id="kw-163"></a>Implied log groups are looked for in the first *character* of the policy, so never found; a new node would share its metadata with the policy, and is visited in the same loop | `internal/enrich/steps/interp/metadata.go:30`, `internal/enrich/steps/interp/metadata.go:290`, `internal/enrich/steps/interp/metadata.go:294` | `handle_implied_resources`, `modules/interpreter.py:746` | By design | corrected by default, [fixture](testdata/corrections/KW-163): nothing is made up, and no policy ends the run |
| KW-164 | P1 | <a id="kw-164"></a>Module outputs: the module searched is the first one in the text, not the one referred to; output names end at the first digit (`subnet1_id` is `subnet`); `.*.id` is removed everywhere; `my_module` is looked up as `my_` | `internal/enrich/steps/interp/modulevars.go:79`, `internal/enrich/steps/interp/modulevars.go:83`, `internal/enrich/steps/interp/modulevars.go:86`, `internal/enrich/steps/interp/modulevars.go:90`, `internal/enrich/steps/interp/modulevars.go:93`, `internal/enrich/steps/interp/modulevars.go:104` | `replace_module_vars`, `modules/interpreter.py:323` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-165 | P1 | <a id="kw-165"></a>Module arguments are resolved after the metadata, with the root module's variables, and damage what later steps read: list items without `var.` become None | `internal/enrich/steps/interp/modulevars.go:174`, `internal/enrich/steps/interp/modulevars.go:178`, `internal/enrich/steps/interp/modulevars.go:236`, `internal/enrich/steps/interp/modulevars.go:284` | `inject_module_variables`, `modules/interpreter.py:132`; `handle_module_vars`, `modules/interpreter.py:81` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-166 | P1 | <a id="kw-166"></a>A splat over ids in a module argument raises `KeyError`; the message for a variable without value is only reached when the value is the text `NOTFOUND` | `internal/enrich/steps/interp/modulevars.go:238`, `internal/enrich/steps/interp/modulevars.go:287` | `handle_module_vars`, `modules/interpreter.py:81`; `replace_variables`, `modules/helpers.py:1690` | By design | corrected by default, [fixture](testdata/corrections/KW-166): the end of the run. The message for a variable without a value stays unreachable: Terraform itself gives it before there is a plan |
| KW-167 | P1 | <a id="kw-167"></a>The plan resolver builds addresses that no node has for nested modules, takes variables and locals for resources, and reads only the first reference and no index | `internal/enrich/steps/interp/planresolver.go:22`, `internal/enrich/steps/interp/planresolver.go:25`, `internal/enrich/steps/interp/planresolver.go:28`, `internal/enrich/steps/interp/planresolver.go:80` | `resolve_all_variables`, `modules/interpreter.py:51` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-168 | P1 | <a id="kw-168"></a>Module names: a resource called `my_module.x` counts as prefixed, and a relative module folder matches anywhere in a path | `internal/enrich/steps/interp/prefix.go:20`, `internal/enrich/steps/interp/prefix.go:104` | `prefix_module_names`, `modules/interpreter.py:664`; `_module_calls_for_file`, `modules/interpreter.py:705` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-169 | P1 | <a id="kw-169"></a>Data sources become `"UNKNOWN"`, the usual spelling for availability zones included, and only until something else has been replaced | `internal/enrich/steps/interp/replace.go:18`, `internal/enrich/steps/interp/replace.go:32` | `replace_data_values`, `modules/interpreter.py:238` | By design | corrected by default, [fixture](testdata/corrections/KW-169): the value of the plan is used, if it is known |
| KW-170 | P1 | <a id="kw-170"></a>Locals with an attribute or index are never found and become None | `internal/enrich/steps/interp/replace.go:66`, `internal/enrich/steps/interp/replace.go:69` | `replace_local_values`, `modules/interpreter.py:272` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-171 | P0 | <a id="kw-171"></a>**An unknown variable gets another module's value**: its name is searched as a substring of names and values in all modules, and the first hit wins | `internal/enrich/steps/interp/replace.go:122`, `internal/enrich/steps/interp/replace.go:126` | `replace_var_values`, `modules/interpreter.py:428` | By design | corrected by default, [fixture](testdata/corrections/KW-171) |
| KW-172 | P1 | <a id="kw-172"></a>Objects as variables: `var.name` takes `var.db.name_prefix` for its own; a missing key gives the whole object; an object becomes a quoted text | `internal/enrich/steps/interp/replace.go:129`, `internal/enrich/steps/interp/replace.go:133`, `internal/enrich/steps/interp/replace.go:284`, `internal/enrich/steps/interp/replace.go:300` | `replace_var_values`, `modules/interpreter.py:428` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-173 | P1 | <a id="kw-173"></a>Variables: names keep their case in the root module but are looked up in lower case, so `var.VpcName` is not found; module folders match by substring; remote modules' variables are filed under the root; `source_dir` is one of them | `internal/enrich/steps/interp/variables.go:19`, `internal/enrich/steps/interp/variables.go:23`, `internal/enrich/steps/interp/variables.go:27`, `internal/enrich/steps/interp/variables.go:29` | `get_variable_values`, `modules/interpreter.py:922` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-174 | P1 | <a id="kw-174"></a>Locals of modules in local folders are filed under the root module, where equal names overwrite each other | `internal/enrich/steps/interp/variables.go:183` | `extract_locals`, `modules/interpreter.py:633` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-197 | P1 | <a id="kw-197"></a>**Links are found by searching the attributes as text**, after variables were replaced in it with regular expressions. An index on an output or a local is lost, so `module.q.urls[1]` links all queues. The general form of KW-156 to KW-174 | `internal/enrich/steps/relations/relations.go:69` | `resolve_all_variables`, `modules/interpreter.py:51`; `check_relationship`, `modules/graphmaker.py:979` | By design (parsed references) | corrected by default, [fixture](testdata/corrections/KW-197), [mapping](testdata/corrections/KW-197.mapping). How it was measured is in [corrections.md](project/internals/corrections.md#typed-references) |

### Names and provider detection

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-175 | P1 | <a id="kw-175"></a>Name helpers disagree on what separates: dots, brackets, `~` and quotes inside keys are each treated differently by different functions | `internal/graph/names.go:21`, `internal/graph/names.go:87`, `internal/graph/names.go:113`, `internal/graph/names.go:137`, `internal/graph/names.go:170`, `internal/graph/names.go:189`, `internal/graph/names.go:254` | `_address_parts`, `modules/helpers.py:493`; `get_no_module_no_number_name`, `modules/helpers.py:721`; `_base_address`, `modules/tfwrapper.py:993`; `_foreach_key`, `modules/graphmaker.py:678` | By design (one address parser) | corrected by default, with KW-49, KW-112 and others: `TestKeysDoNotMatter` puts dots, brackets, "~", spaces and type names into the keys of three golden cases, and the diagrams stay the same. `--compat terravision` has the helpers as they are |
| KW-176 | P2 | <a id="kw-176"></a>`module.` need not be at the start of a name to be cut off, and `data.` is only dropped inside a module | `internal/graph/names.go:46` | `get_no_module_name`, `modules/helpers.py:474` | By design | cannot reproduce: a name with `module.` elsewhere than at the start is no address, except in a key, which is read right (`TestKeysDoNotMatter`). Data sources lose their `data.` before they get here |
| KW-177 | P1 | <a id="kw-177"></a>Terraform functions and expressions are cleaned by text: what else an expression holds is lost, `.id}` and `~` go everywhere, and an end marker that is missing takes the rest of the text | `internal/graph/names.go:343`, `internal/graph/names.go:375`, `internal/graph/names.go:387`, `internal/graph/names.go:441` | `remove_terraform_functions`, `modules/helpers.py:2338`; `cleanup`, `modules/helpers.py:2269`; `strip_var_curlies`, `modules/helpers.py:2237`; `find_between`, `modules/helpers.py:830` | By design | corrected by default for links, with KW-197. The values of attributes stay as they are |
| KW-178 | P2 | <a id="kw-178"></a>A provider is read from any dot-separated part, so a node *named* like a type counts; `tv_` types are not recognised; a key with `]` hides the type | `internal/build/build.go:174`, `internal/graph/provider.go:63`, `internal/graph/provider.go:80` | `get_provider_for_resource`, `modules/provider_detector.py:79`; `get_graph_node_provider`, `modules/provider_detector.py:116` | By design | corrected by default when the provider of a plan is found, `TestProviderByType` |
| KW-179 | P2 | <a id="kw-179"></a>Dangling targets become nodes unless their only parents are of a type that is hidden for *any* provider | `internal/graph/file.go:208` | `_add_leaf_targets`, `modules/tfwrapper.py:1002` | Fix (with KW-49) | wontfix: types have the prefix of their provider, and a graph file has one provider. Only `random_password` is hidden for AWS alone: in a graph file of another cloud, a target that nothing but a password points at, and that is no node itself, is not drawn. `gocasso validate` does not say so |

### Found later

While writing the examples, and by the invariants that a diagram has to meet with all corrections on (`TestDefaultInvariants`).

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-199 | P1 | <a id="kw-199"></a>Of several security groups of one resource the reference draws the box of the first; the others are in nothing and go. Found when the typed references gave an ECS service all three of its groups | `internal/enrich/steps/handlers/aws/securitygroups.go:91` | `handle_sg_relationships`, `modules/resource_handlers_aws.py:331` | Fix (boxes inside each other) | corrected by default, [fixture](testdata/corrections/KW-199) |
| KW-200 | P1 | <a id="kw-200"></a>Annotations: an arrow with a label is added although there is one the other way, and `disconnect` only takes away one direction, at an early step, so that a later one draws the other or the link comes back. Found while writing the examples | `internal/enrich/steps/annot/annotations.go:339` | `modify_nodes`, `modules/annotations.py:489` | Fix | corrected by default, [fixture](testdata/corrections/KW-200), [queue](testdata/corrections/KW-200.queue). With a label only the arrow that is there stays, also where KW-01 used to leave both ([fixture](testdata/corrections/KW-01.label)) |
| KW-201 | P1 | <a id="kw-201"></a>Annotations: a pattern among the targets of `connect` becomes a node of that name; a pattern in `remove` that matches nothing, or every resource, and a flow step on a missing node do so without a word. Found while writing the examples | `internal/engine/compile.go:438`, `internal/enrich/steps/annot/annotations.go:343` | `modify_nodes`, `modules/annotations.py:489` | Fix | corrected by default, [fixture](testdata/corrections/KW-201); flow steps: `TestStepsWithoutANode` |
| KW-202 | P1 | <a id="kw-202"></a>A load balancer gets a copy in each subnet only if its block names them. With `subnets = var.subnets`, as in a module, it is drawn once. Found while writing the examples | `internal/enrich/steps/expand/counts.go:43` | `detect_and_set_counts`, `modules/graphmaker.py:358` | Fix (parsed references) | corrected by default, [fixture](testdata/corrections/KW-202) |
| KW-203 | P1 | <a id="kw-203"></a>An event source mapping whose source is in a module, or is no queue, stream or table, stays as a node without an icon. Found while writing the examples | `internal/enrich/steps/handlers/aws/match.go:131` | `link_peers_via_intermediary`, `modules/resource_transformers.py:877` | Fix | corrected by default, [fixture](testdata/corrections/KW-203). A mapping between `for_each` resources is [right with KW-197](testdata/corrections/KW-197.mapping) |
| KW-204 | P1 | <a id="kw-204"></a>GCP: the logging sink that the automatic annotations make up for machines is put into a group of machines, as the name of its type starts the same. Found while writing the examples | `internal/enrich/steps/annot/annotations.go:26` | `add_annotations`, `modules/annotations.py:267` | Fix | corrected by default, [fixture](testdata/corrections/KW-204) |
| KW-205 | P1 | <a id="kw-205"></a>A database, or another resource in several subnets, is also put in a subnet that the plan deletes, as when a count goes from 3 to 2. Found while writing the examples | `internal/enrich/steps/handlers/aws/databases.go:48` | `place_databases`, `modules/resource_handlers_aws.py:1955` | Fix | corrected by default, [fixture](testdata/corrections/KW-205) |
| KW-206 | P2 | <a id="kw-206"></a>`--show_services` lists the names from inside the program, such as `aws_rds_postgres`, and not those of the exported graph. Found while writing the examples | `internal/engine/state.go:19` | `graphdata`, `terravision/terravision.py:692` | Fix | corrected by default, `TestServicesHaveExportedNames` |
| KW-207 | P1 | <a id="kw-207"></a>A node can be in many boxes, and the order of drawing decides which shows it: a cache subnet group of two subnets is drawn in the first, a GKE cluster is in its node pool and the pool in the cluster. Found with all corrections on together | `internal/enrich/containers.go:24` | none: `modules/drawing.py` | Fix (one box) | corrected by default, [fixture](testdata/corrections/KW-207), [azure](testdata/corrections/KW-207.azure), [cluster](testdata/corrections/KW-207.cluster) |
| KW-208 | P1 | <a id="kw-208"></a>GCP: a GKE cluster is a box, so the arrow to the registry that the automatic annotations give it puts the registry inside. Found with all corrections on together | `internal/enrich/steps/annot/annotations.go:32` | `add_annotations`, `modules/annotations.py:267` | Fix | corrected by default, [fixture](testdata/corrections/KW-208) |
| KW-209 | P1 | <a id="kw-209"></a>A link to a resource that an earlier step replaced by copies goes to the second copy only, so the first is not in its security group; or to the original, which is then drawn besides its copies. Found with all corrections on together | `internal/enrich/steps/expand/multiple.go:288` | `handle_count_resources`, `modules/graphmaker.py:2592` | Fix | corrected by default, [fixture](testdata/corrections/KW-209) |
| KW-210 | P0 | <a id="kw-210"></a>**What a module protects has no security group.** Resources that get their subnet late, by ids in the plan, are drawn without their groups, which are gone by then. In `aws/nested-modules` that is every group. Found with all corrections on together | `internal/enrich/steps/relations/protect.go:20` | `aws_handle_sg`, `modules/resource_handlers_aws.py:463` | Fix (typed references) | corrected by default, [fixture](testdata/corrections/KW-210) |
| KW-211 | P1 | <a id="kw-211"></a>A source counts as a Git repository only if its host contains `.com`, `.net`, `.org`, `.io` or `.biz`, and as one without `git::` only on three hosts. Everything else, such as `https://git.company.dev/a/b`, `ssh://`, `file://` or a path, is looked up in the public Terraform registry, which learns of an address that is none of its business. Found by the second acceptance test | `internal/ingest/source/getter/address.go:27`, `internal/graph/names.go:360` | `get_clone_url`, `modules/gitlibs.py`; `check_for_domain`, `modules/helpers.py` | By design (Terraform's grammar) | corrected by default: `TestClassify`, `TestNothingLeaksToTheRegistry`, `TestCloneFromAnywhere` in `internal/ingest/source/getter`, `TestSourcesOfAllKinds` in `internal/engine` |
| KW-212 | P1 | <a id="kw-212"></a>A container with nothing in it is left out, and so is every box around it that has nothing else: a subnet, a firewall, a GKE node pool, and with KW-207 the cluster, its subnet and its network. A box is a resource like any other. Found by the second acceptance test | `internal/scene/build/plan.go:261` | `_is_drawable_group`, `handle_group`, `modules/drawing.py` | Fix | corrected by default: it gets an empty frame, and a peering of two empty networks its line (`TestEmptyBoxesKeepTheirFrames`, `TestClusterWithNodePools`, `TestNothingIsOmitted`). About the drawing and not the graph, so there is no switch but `--compat terravision`, which draws as the reference does |

### Replay

| ID | Pri | Behaviour | Go | Python | Disposition | Status |
|---|---|---|---|---|---|---|
| KW-180 | P2 | <a id="kw-180"></a>A replayed `tfdata.json` ignores `--annotate`, saved AI annotations and variable files without a word, and edits the recorded "original" graph in place; unlike it, we warn about the ignored option | `internal/enrich/state.go:235` | `load_json_source`, `modules/tfwrapper.py:938`; `compile_tfdata`, `terravision/terravision.py:209` | Keep, with a warning | wontfix: kept, with a warning |

### Base graph, source and plan

Marked in the code of `internal/build` and `internal/ingest` while they were written, and given an entry in M10. Evidence: the Python was read, and the tests of the packages compare with it. The corrections of M10 do not reach these packages, except that a state from `build.New` can carry them.

| ID | Pri | Behaviour | Go | Disposition | Status |
|---|---|---|---|---|---|
| KW-181 | P2 | <a id="kw-181"></a>A for_each key with a quote or backslash is escaped in the address, so it is not recognised there and added once more | `internal/build/build.go:211` | Fix | corrected by default, [fixture](testdata/corrections/KW-181) |
| KW-182 | P1 | <a id="kw-182"></a>Objects of Terraform's graph go by name inside modules and by label elsewhere, and a resource that is not found is looked up without its module, so it can be taken for one of the same name at the top level | `internal/build/build.go:278`, `internal/build/build.go:308` | By design | corrected by default, [fixture](testdata/corrections/KW-182) |
| KW-183 | P0 | <a id="kw-183"></a>**The base graph is joined by text too**: an edge is used if its end occurs anywhere in a node's name, goes to another resource if that is the only one that starts like it, and reversed types are not recognised in modules | `internal/build/build.go:361` | By design (parsed addresses) | corrected by default, [fixture](testdata/corrections/KW-183), `TestCorrections` in `internal/build` |
| KW-184 | P2 | <a id="kw-184"></a>Whether plan and source belong together is judged by the first managed resource alone | `internal/build/consistency.go:20` | Fix | corrected by default, `TestAnyResourceShowsTheProject` |
| KW-185 | P1 | <a id="kw-185"></a>Module addresses: the archive type is read from the end of the path, a `ref` that is not the first parameter is not seen, the cache folder leaves out the version, and signed URLs lose their query | `internal/ingest/source/getter/address.go:51`, `internal/ingest/source/getter/address.go:87`, `internal/ingest/source/getter/address.go:158`, `internal/ingest/source/getter/archive.go:33`, `internal/ingest/source/getter/getter.go:130` | By design (KW-73) | corrected by default, `TestExactAddresses`, `TestSignedArchive` |
| KW-186 | P1 | <a id="kw-186"></a>Without a version constraint, or with one that nothing meets, a registry module is read from the default branch, without a word; 5.48 is not 5.48.0, and `!=` is unknown | `internal/ingest/source/getter/registry.go:42`, `internal/ingest/source/getter/version.go:33` | By design | corrected by default, `TestReleases` |
| KW-187 | P2 | <a id="kw-187"></a>The parser in the shape of python-hcl2 keeps its oddities: comments and newlines in block headers become labels, a bare name equals a text, a number as the result of a `for` loses the file | `internal/ingest/source/pyhcl2/serialize.go:105`, `internal/ingest/source/pyhcl2/serialize.go:165`, `internal/ingest/source/pyhcl2/serialize.go:248`, `internal/ingest/source/pyhcl2/serialize.go:285`, `internal/ingest/source/pyhcl2/serialize.go:431`, `internal/ingest/source/pyhcl2/serialize.go:476`, `internal/ingest/source/pyhcl2/serialize.go:574` | By design (`hcl/v2`) | wontfix: the values it gives are compared with those of TerraVision. Links come from the plan and the syntax of the source (KW-197), not from it |
| KW-188 | P1 | <a id="kw-188"></a>Of several sources only the last has its modules recorded, and a second module call of the same name replaces the first, wherever it is | `internal/ingest/source/source.go:132`, `internal/ingest/source/source.go:524` | By design | corrected by default, `TestModulesOfAllSources`. That two calls of one name share an entry in `module_source_dict` has no effect: links go by the configuration in the plan (KW-197), which knows them apart |
| KW-189 | P2 | <a id="kw-189"></a>Without variable files, the `.tf` files with variable blocks count as variable files | `internal/ingest/source/source.go:215` | By design | corrected by default, `TestCodeIsNoVariableFile` |
| KW-190 | P1 | <a id="kw-190"></a>`.tf.json` and `.tofu` files are not read, and override files count as ordinary ones | `internal/ingest/source/source.go:444` | Fix | corrected by default, `TestAllKindsOfFiles`, `TestTofuFilesAreRead` |
| KW-191 | P1 | <a id="kw-191"></a>Modules are looked for in `~/.terraform/modules` first, and in `modules.json` by the bare name of the call, so a nested module is not found or taken for another | `internal/ingest/source/source.go:660`, `internal/ingest/source/source.go:663` | By design | corrected by default, `TestModulePaths` |
| KW-192 | P1 | <a id="kw-192"></a>Terragrunt: a unit with units below it is left out, two paths can give one name, edges keep numbers that are not unique, and links between units are missing in a replay | `internal/ingest/terragrunt/config.go:31`, `internal/ingest/terragrunt/config.go:198`, `internal/ingest/terragrunt/merge.go:40`, `internal/ingest/terragrunt/run.go:49` | Fix (with KW-74) | corrected by default with KW-74: units are found and named by path, `TestUnitsWithinUnits`, and a replay has the links, `TestStackReplay`. Numbers of edges are those of one unit. `--correction KW-74=off` has all of it as it was |
| KW-193 | P2 | <a id="kw-193"></a>A `cloud` block is found by text, comments included | `internal/ingest/tfexec/override.go:70` | Fix | corrected in every profile, `TestCloudBlock`: the blocks are parsed. In TerraVision, such a comment costs a message that does not apply and the option `-reconfigure` of `init`; no diagram depends on it. A file that does not parse is still searched as text |

## 18. Where each entry is reproduced

For the corrections milestone: the place in the code where the behaviour of an entry in sections 3 to 13 is reproduced today. An entry that is not here belongs to a part that is not written yet, or its behaviour was not taken over.

| ID | Go | Note |
|---|---|---|
| KW-01 | `internal/enrich/steps/relations/relations.go:72` |  |
| KW-02 | `internal/enrich/steps/relations/relations.go:72` | Follows from KW-01 |
| KW-03 | `internal/enrich/steps/relations/direction.go:17` |  |
| KW-04 | `internal/enrich/steps/relations/direction.go:17` |  |
| KW-05 | `internal/enrich/steps/handlers/aws/loadbalancers.go:15`, `internal/enrich/steps/shaping/consolidate.go:21`, `internal/enrich/steps/handlers/lookup.go:11` | The families are the table `ConsolidatedNodes` of each provider in `internal/rules` |
| KW-06 | `internal/enrich/steps/relations/relations.go:211` |  |
| KW-07 | `internal/enrich/steps/annot/annotations.go:63` |  |
| KW-08 | `internal/enrich/steps/handlers/boxes.go:179` |  |
| KW-09 | `internal/enrich/steps/shaping/simplify.go:662` |  |
| KW-10 | `internal/enrich/steps/handlers/azure/lookup.go:105`, `internal/enrich/steps/relations/datasources.go:221`, `internal/enrich/steps/relations/relations.go:278`, `internal/graph/graph.go:268` |  |
| KW-11 | `internal/enrich/steps/handlers/aws/autoscaling.go:85`, `internal/enrich/steps/relations/relations.go:278`, `internal/graph/names.go:310` |  |
| KW-12 | `internal/enrich/steps/interp/metadata.go:147` |  |
| KW-13 | `internal/enrich/steps/interp/metadata.go:127`, `internal/enrich/steps/interp/prefix.go:16` |  |
| KW-14 | `internal/enrich/steps/relations/modules.go:23` |  |
| KW-15 | `internal/enrich/steps/relations/datasources.go:176` |  |
| KW-16 | `internal/enrich/steps/relations/datasources.go:135` |  |
| KW-17 | `internal/enrich/steps/handlers/gcp/igm.go:47`, `internal/enrich/steps/relations/relations.go:169` | In step 5, and again for GCP instance groups |
| KW-18 | `internal/enrich/steps/expand/multiple.go:346`, `internal/enrich/steps/relations/relations.go:369` |  |
| KW-19 | `internal/enrich/steps/handlers/aws/register.go:92`, `internal/enrich/steps/handlers/azure/network.go:91`, `internal/enrich/steps/shaping/variants.go:35` |  |
| KW-20 | `internal/enrich/steps/expand/multiple.go:400`, `internal/enrich/steps/expand/multiple.go:575`, `internal/enrich/steps/expand/securitygroups.go:150`, `internal/enrich/steps/handlers/aws/match.go:92`, `internal/enrich/steps/handlers/aws/placement.go:175`, `internal/enrich/steps/handlers/azure/zones.go:139` |  |
| KW-21 | `internal/enrich/steps/expand/multiple.go:179` |  |
| KW-22 | `internal/enrich/steps/expand/counts.go:449`, `internal/enrich/steps/expand/counts.go:499` |  |
| KW-23 | `internal/enrich/steps/handlers/expand.go:75` |  |
| KW-24 | `internal/enrich/steps/handlers/expand.go:62` |  |
| KW-25 | `internal/enrich/steps/handlers/aws/match.go:92` |  |
| KW-26 | `internal/enrich/steps/handlers/steps.go:44` |  |
| KW-27 | `internal/enrich/steps/handlers/lookup.go:38` |  |
| KW-28 | `internal/enrich/steps/handlers/lookup.go:38`, `internal/enrich/steps/shaping/variants.go:43` |  |
| KW-29 | `internal/enrich/steps/handlers/azure/zones.go:18` |  |
| KW-30 | `internal/enrich/steps/handlers/gcp/loadbalancers.go:21`, `internal/rules/gcp/tables_gen.go:365` | Comes from the handler table, not from code |
| KW-31 | `internal/enrich/steps/handlers/aws/efs.go:15` |  |
| KW-32 | `internal/enrich/steps/handlers/azure/register.go:50`, `internal/enrich/steps/handlers/gcp/register.go:29` |  |
| KW-33 | `internal/enrich/steps/handlers/steps.go:47` |  |
| KW-34 | `internal/enrich/steps/handlers/aws/nat.go:23` | Not reproduced: v0.60 reads the route tables, not the name |
| KW-35 | `internal/enrich/steps/annot/annotations.go:333` |  |
| KW-36 | `internal/enrich/steps/annot/annotations.go:333`, `internal/enrich/steps/annot/annotations.go:647` |  |
| KW-38 | `internal/enrich/steps/annot/annotations.go:172`, `internal/enrich/steps/annot/merge.go:69` |  |
| KW-39 | `internal/enrich/steps/annot/merge.go:21` |  |
| KW-40 | `internal/enrich/steps/annot/annotations.go:172` |  |
| KW-43 | `internal/enrich/steps/annot/annotations.go:140` | The whole AI file is applied, `remove` included; nothing calls it yet |
| KW-49 | `internal/enrich/step.go:232`, `internal/graph/file.go:208` | The loader's heuristic; the export is not corrected |
| KW-50 | `internal/graph/file.go:17` | Exports use the `tv_` names of v0.60 |
| KW-67 | `internal/enrich/steps/interp/replace.go:119` |  |
| KW-68 | `internal/enrich/steps/interp/replace.go:63` |  |
| KW-75 | `internal/build/build.go:160`, `internal/graph/provider.go:125` |  |

The operation-level defects at the end of section 6 are now KW-145.
