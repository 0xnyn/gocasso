# Rendering: internals

The user side is in [Pictures and PDF](../../docs/guide/output/pictures.md), [Layout engines](../../docs/guide/shape/layout.md) and [draw.io](../../docs/workflows/drawio/file.md).

How gocasso turns a finished graph into a picture, how to add an output format, and how the result compares with TerraVision 0.60.0 ("the reference").

```
enrich.State -> scene/build -> scene.Scene -> layout engine -> layout/adjust -> layout.Geometry -> render/<format>
                 what to draw,   boxes with     layered          captions, routes,    where it goes
                 in which box    exact sizes    or dot           labels, furniture
```

One layout serves every format of a run.

| Package | Holds |
|---|---|
| `internal/scene` | `Scene`, `Box`, `Edge`, `Block`, `Item`: data only, no positions |
| `internal/scene/build` | The port of the reference's `drawing.py`; the only package here that knows graphs and rules |
| `internal/scene/mark` | Puts the signs of an overlay on a scene: [Marks](../../docs/guide/overlays/marks.md) |
| `internal/scene/detail` | Views with less detail: [Detail](../../docs/guide/shape/detail.md) |
| `internal/scene/label`, `scene/text` | Label functions; text widths from the bundled Liberation Sans, with kerning |
| `internal/style` | Containers from the reference's class data in `internal/icons`; node cards and line styles |
| `internal/layout` | `Engine`, `Geometry`; subpackages `layered`, `dot`, `adjust`, `measure`; with build tags `elk` and `graphviz` |
| `internal/render` | `Renderer`, `Canvas`, `Draw`; subpackages `svg`, `raster` and others |
| `internal/engine` | `LoadGraph`, `Render` |

Lengths are points, `y` grows downwards. The SVG displays at half size, because its labels are 28 points high.

## Add a format

1. Implement `render.Renderer` in `internal/render/<format>`.
2. Add it to `Formats` and `renderer` in `internal/engine/render.go`. The command line takes its list from there.

```go
type Renderer interface {
	Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error
}
```

`g.Boxes`, `g.Titles` and `g.Badges` are indexed like `s.Boxes`, and `g.Routes` like `s.Edges`. Both values are shared between formats: do not change them. Call `g.Check(s)` first; it catches a geometry that does not belong to the scene.

A format that **draws shapes** should implement `render.Canvas` and call `render.Draw`, as SVG, the pixel formats and PDF do. Then the pictures cannot differ:

```go
func (r Renderer) Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error {
	if err := g.Check(s); err != nil {
		return err
	}
	c := newCanvas(g.W, g.H, s.Images) // Rect, Disc, Line, Polygon, Text, Image, Begin, End
	render.Draw(c, s, g)
	return c.encode(w)
}
```

- `Canvas.Image(r, i)` draws `s.Images[i]`, which holds the file's bytes and media type.
- `Text.Y` is the baseline. `Text.W` is the measured width; a renderer that uses the same font should agree with it.
- `Style.Dashed` in SVG means dashes of 4 and gaps of 3 line widths.

**draw.io** needs meaning rather than shapes, so it reads the scene itself:

| Need | Where |
|---|---|
| Nesting | `Box.Parent`, `Box.Children`; a parent comes before its children |
| Native shape | `Box.Type` for a node, `Box.Class` for a container; `s.Images[Box.Icon].Path` for a fallback by icon file |
| Label | `Box.Label` on one line, `Box.Lines` as on the card |
| Badge, flow steps | `Box.Badge`, `Box.Steps`, `Edge.Steps` |
| Mark | `Box.Mark`, `Edge.Mark`; its place is `Box.MarkArea(g.Boxes[i])`, `Edge.MarkArea(g.Routes[i].Label)` |
| Made up by enrichment | `Box.Inferred`; `Box.Style` is dashed then |
| Line | `Edge.Kind`, `Both`, `Dashed`, `Color`, `Text`; way points in `Route.Points` |

**HTML** can embed the SVG. Every box and line is a `<g>` with a stable `id` and `class="node"`, `"edge"` or `"cluster"`. Its `<title>` is the resource address, or `from->to`, as in Graphviz output; `<desc>` has the readable label. A container's caption is a second group, `<id>-title`, a line's label `<id>-label`, and a mark `<id>-mark` with `class="mark"`. `Result.Scene` has the same IDs.

## What is drawn

`internal/scene/build/plan.go` follows the reference's rules. `testdata/render/reference.json.gz` records what the reference itself draws for all 126 inputs (41 golden cases, 85 graph files), plain and with `--simplified`. A test compares the plan, with `build.Options.Reference`, with it: **252 of 252 match in every box, node, container, arrow, style, direction and arrow label** (8,708 items). The 37,702 labels and address ranges for the same nodes match in all three name modes, before [long ones are shortened](../../docs/guide/shape/labels.md#labels-that-are-too-long).

Ported rules: draw order; hidden types; types of other clouds; empty groups; a box waits for its parent; adoption of logical groups; nodes in several boxes; outer and edge nodes; shared services; always and never drawn lines; permission arrows (dashed); two-way arrows; labels, also those of merged nodes; peerings as one line between networks; many arrows between a box and one end as a single line; badges; flow steps in either direction; legend; CIDR captions; rows for unconnected siblings.

### Changed on purpose

| Reference | gocasso | Why |
|---|---|---|
| A box whose members are all in other boxes is an empty frame; one without members is not drawn | Both are an empty frame. With `--compat terravision` both are left out, and a warning names them | A subnet or node pool is a resource too, and nothing vanishes without a word |
| Two boxes that list each other: the first contains the other | The outer kind contains the inner, by the order of `GROUP_NODES`, with AWS accounts and regions first. A box with nothing else in it, such as a GKE node pool, keeps its frame | The order in the file says nothing; the pools were not to be seen |
| An arrow from a shared service is never drawn, although `ALWAYS_DRAW_LINE` has the other end | Drawn, as for one to a shared service | KW-56 |
| An EKS cluster has the icon of a group of EC2 instances, like its nodes | The icon of EKS | One cluster looked like another node group |
| Labels that are too long are cut at the end | [Shortened](../../docs/guide/shape/labels.md#labels-that-are-too-long) so that they stay different | The end is what tells resources apart |
| A name with "random", "empty", "blank" or "null_" in it, that of the module included, gives no label | Only the type decides: resources of the providers random and null, and nodes that only take up space | KW-123 |
| A security group that is split, one part for each resource it protects, has that resource in its caption: "Security Group ALB This" | The name of the group alone: "Security Group ALB" | The resource is in the box anyway |
| Google Cloud: black lines, and black borders around networks, on blue | Lines have a white edge on both sides (not in draw.io), and borders on blue are white | Hard to follow |
| The footer has the source as it was given | A path is relative to the working directory, or its last two parts, with `~` for a home directory; a URL has no user, password or parameters other than the version | Diagrams are shared |
| A flow step replaces a security-group badge on the same node | Both are shown | Appendix C, bug 5 |
| A node that lists its caller loses its metadata while drawing; a renamed node's is never found | Kept | Appendix C; no known graph is affected |
| Such a node is declared in the last box used, possibly outside the cloud, even if it is a badge | In the cloud; not if it is a badge | Same |
| Nodes 2.8 to 7.5 inches wide, gaps of 3 and 6 inches | Icons of 128 (AWS), 104 (Azure), 92 (Google Cloud) points, gaps near 1 inch, smaller margins and caption icons | Labels take more of the page |
| Google Cloud text is 36 points, other text 28 | 28 for all | One scale |
| Auto Scaling caption: icon above text | Icon beside text | Less height |
| Arrow labels `#5b9bd5` | `#1F6FB2` | Too pale on white |
| Footer shows TerraVision's logo | No logo | It is not our logo |
| Long title, arrow label or legend text on one line | Wrapped | They widened the page |
| Colour names from Graphviz | `#RRGGBB`, `#RGB` and common names; else the default | Nothing from a file reaches the output unchecked |

### Labels

This is where labels differ from TerraVision's on purpose. A label that fits is the same. One that does not:

| TerraVision | gocasso |
|---|---|
| CloudWatch Metric<br />Alarm Cpu Utili... | CloudWatch … Alarm<br />Cpu Utilization<br />High |
| Linux Virtual<br />Machine Scale... | Linux Virtual<br />Machine Scale Set<br />Main |

`build.Options.Reference` brings back TerraVision's labels and lines for comparisons. It has no flag.

## Marks

An overlay can say something about a node or container in a few characters: `+`, `~`, `$412`. See [Overlays](../../docs/guide/overlays/plan-changes.md) for where they come from.

```go
marked, notDrawn, err := mark.Apply(s, map[string]scene.Mark{
	"aws_lambda_function.api": {Text: "~", Tone: "update", Title: "update"},
})
```

`Apply` returns a copy. Marks take no room of their own, so any set of them, or none, has the same layout; `Apply` can come before or after it. Each kind of sign has its own corner:

Below the diagram is a legend of the marks that are in it, with a heading for the overlay: "Planned changes", "Compared with the state" or "Costs". It is `Scene.MarkLegend`, apart from the legend of flows, inferred resources and units, so that it has no say in the arrangement. It has a place only if `Apply` comes before `adjust.Finish`. The HTML page has a legend of its own that changes with the overlay, so this one is left out there.

![Planned changes as marks](../../docs/img/marks-changes.png)

![Costs as marks](../../docs/img/marks-costs.png)

With the correction of KW-07, enrichment marks what it made up, such as the log group of a function, with the attribute `_inferred`. `Box.Inferred` is set for these. Every format draws them with a dashed grey frame, around the card or the bare icon, and the legend explains it. SVG adds "(inferred)" to the description, draw.io a tooltip, HTML a sentence in the details. The label stays as it is. A container that is dashed anyway, such as a logical group, looks the same; only the words tell.

## Units of a stack

For [several root modules](../../docs/guide/inputs/stacks.md), `build.Options.Units` has what the graph has no place for. The scene makes ordinary boxes and lines of it, so every format draws them:

| In the scene | Drawn as |
|---|---|
| `Edge.Kind` is `UnitLink` | A dashed line, `#475467`, 3.5 points wide, from the box of a unit to that of the one it depends on. Only if no line between their resources joins the two |
| `Box.Missing`, with the reason in `Box.Note` | An empty container with a dashed frame: red if the unit failed, grey if nothing of it is drawn. In SVG the reason is the title, in draw.io the tooltip, in HTML it is in the details |
| `Box.Note` of a resource | "Unit: app", in the same places except for SVG |
| `Scene.Legend` | What the frames and the line mean, and in the view by networks the dependencies that no line shows |

A subnet that is empty only because its resources are in the boxes of other units keeps its frame.

## Detail

`detail.View(state, env, level)` returns a state with less in it. The one given is not changed.

Azure and Google Cloud have no such links. Their NAT gateways are left out of these views, and the full view shows what the code says: the association leads from its own subnet to the NAT gateway in Azure, and a `google_compute_router_nat` is in the subnetwork that it names, or with its router. `TestNATLinksFollowTheRoutes` checks all inputs.

`TestNoLinkIsMadeUp` in `internal/scene/detail` checks every arrow and box of both levels against the full graph, for all 126 inputs. With `--compat terravision` or `--correction KW-213=off`, links go through everything, as in TerraVision.

## Layout

[Installation](../../docs/guide/start/install.md#other-layout-engines) shows how to build with the tags. `engine.Layouts()` returns what a program has. After any engine, `adjust` puts captions in place and routes again every line that has no route, crosses a caption, or runs through a box it has nothing to do with.

### The layered engine

It lays out one container at a time, the innermost first; to its container, a finished one is a box of known size.

1. **Rows.** Lines between two children decide which is above the other. Circles are opened where a line first enters them. Children without lines among themselves form a grid. A node whose lines all lead out of its container goes to the side that they leave by: an internet gateway is at the bottom if the internet is below.
2. **Order.** Each row is sorted by the mean place of what its boxes are connected to, up and down several times, then neighbours are swapped while that removes crossings. The order with the fewest is kept.
3. **Places.** Boxes move sideways, without changing their order, to where the sum of the squares of the bends is least. Lines are aligned at the resource where they end, however deep it is in a container, not at the middle of the container.

What a container does not know at first is where the lines that leave it lead. So all of this is done four times, each time with the positions of the time before.

Then there are choices that the graph does not decide. Up to 150 lines and 300 boxes, each is drawn, its lines are routed by `adjust`, and the best is kept, by size of the page, length, crossings and bends:

- subnets as tiers or side by side;
- if the page is too tall, a part beside the rest: see the rules below. The boxes of up to 24 ways are placed, and the best four of these get lines. That is done up to three times, for different containers;
- zones with the same content alike: one of them is the model for the others, which repeat it or mirror it;
- wide rows in two, how much lines to the outside count, and medians instead of means for the order;
- eight other orders to start the sorting from, if there are more than two crossings. They are shuffled, in the same way each time;
- zones by name or not.

A placement that came up before is not routed again. If the best still has a flaw, such as a label on a node, it is drawn again with more space, at most four times. In larger scenes only tiers and fold are tried, and compared without routes.

Plans are drawn on up to four processors at a time. The result does not depend on how many there are.

### Time limit

`RenderOptions.Timeout`, which is `--timeout` on the command line, limits the drawing. After four fifths of it the layout ends with the best picture it has; the rest is for writing the files. `Geometry.Hurried` is set then, and the user is told "Layout simplified to meet the time limit". Lines that had no way yet are straight, whatever is in between, and labels are in the middle of their lines. So the picture depends on how fast the machine is. `dot`, `elk` and `graphviz` have no picture before they are done, and return an error instead. A file that is not finished when all of the time is over is an error too: "the png file was not finished after 3s". A context that is cancelled always ends in an error.

`layout.Late` and `layout.Stopped` tell the two apart; every loop that can take long asks them.

The router then tries to do better for lines that cross others, whoever drew them: it looks for another way, or swaps the places of two lines on one side of a box. Each change must make the sum of length, bends (45 points each) and crossings (150) smaller. A bend on another line, or two lines that turn at the same place, costs 1,000, because a reader would follow the wrong one; the search avoids it as well. It makes at most 200 searches for this, and there is a limit to the places that they look at, so large diagrams get less of it. For the picture that is shown, with up to 300 boxes, it then takes away two lines that cross, draws both again, and keeps that if it is better, up to 300 times, again with a limit on the places. A line leads straight into its arrowhead for at least one and a half times the head's length, and never through a flow step or badge of its node.

**Labels** go where they cover no box, caption, other label, other line or arrowhead. If only lines are in the way of a place, `adjust.MakeRoom` looks for other ways for these, unless they get worse by more than 800 points. If that fails, the label stays on the line, and the score "label on another line" counts it.

### Scores

"First" is the engine as it was on the morning of 2026-12-23, "second" as it was at the second acceptance test that day. "Structure" is every count that must be zero: boxes outside their container or overlapping, lines through unrelated boxes or captions or along borders, labels on nodes, stacked zones, arrowheads right after a bend.

The columns "first" and "second" had the same inputs. Since then enrichment draws empty containers, such as firewall rules and unused subnets, which changes a few inputs, all golden ones, and makes their pages larger.

| | first | second | now |
|---|---:|---:|---:|
| **The 12 graphs of spike S1, without annotations** | | | |
| Structure | 0 | 0 | not measured again |
| Crossings | 298 | 202 | |
| Bends | 640 | 640 | |
| Edge length, thousand points | 350 | 358 | |
| Pages over 1.6 times as high as wide | 2 | 0 | |
| **29 annotated graphs** | | | |
| Structure | 0 | 0 | **0** |
| Crossings | 338 | 202 | **203** |
| Bends on another line | not listed | 2 | **0** |
| Bends | 1,234 | 1,187 | **1,185** |
| Edge length, thousand points | 576 | 581 | **578** |
| Length of peerings, points | 913 | 913 | **913** |
| Pages over 1.6 times as high as wide | 4 | 0 | **0** |
| **All 126 inputs, with annotations** | | | |
| Structure | 0 | 0 | **0** |
| Crossings | 864 | 536 | **536** |
| Bends on another line | 16 | 4 | **0** |
| Pairs of lines that turn at the same place | not measured | 2 | **0** |
| Pairs of lines on top of each other | not measured | 0 | **0** |
| Bends | 3,033 | 2,914 | **2,921** |
| Edge length, thousand points | 1,460 | 1,446 | **1,445** |
| Sum of page heights, thousand points | 365 | 357 | **359** |
| Pages over 1.6 times as high as wide | 12 | 1 | **1** |
| Labels on another line | 16 | 0 | **0** |
| Labels on an arrowhead | 10 | 0 | **0** |
| Lines through a flow step or badge of their node | 0 | 0 | **0** |
| Zones with the same content, arranged differently, of 39 pairs | 11 | 0 | **0** |
| Nodes away from the side where all their lines lead | 15 | 3 | **3** |

| Crossings | first | second | now |
|---|---:|---:|---:|
| `golden/aws/wordpress` | 145 | 108 | **109** |
| `patterns/aws-wordpress-ecs` | 62 | 33 | **33** |
| `gallery/aws-payments-processing` | 39 | 29 | **28** |
| `examples/02-terraform-aws` | 38 | 16 | not measured again |

The golden cases depend on the [corrections](../../docs/reference/corrections.md) that are on; those of KW-03, 05, 06 and 07 became the default that day, and `wordpress` has more lines since. That is why "before" is not what older versions of this page say, and why their numbers for elk and Graphviz are not repeated here: these were not measured again. On 29 annotated graphs, which corrections do not touch, elk had 392 crossings, 1,326 bends, 858 thousand points of lines and 4 tall pages, and Graphviz 312, 1,078, 630 and 2.

The 29 are, from the gallery, `aws-`: agentcore-multi-agent, eks-karpenter, event-driven, hybrid-direct-connect, media-processing, multi-account-network, multi-region, payments-processing, saas-multi-tenant, vm-lift-and-shift; `azure-`: aks, batch-hpc, hub-spoke, hybrid-expressroute, multi-region-dr, payments-processing, saas-multi-tenant, security-monitoring, three-tier, vm-scale-set-web; `gcp-`: cloud-run-microservices, gke, hybrid-interconnect, multi-region-dr, payments-processing, saas-multi-tenant, shared-vpc-landing-zone, streaming-bigquery, three-tier.

`TestInvariants` checks the structure for all 126 inputs, each also simplified, and for `layered` also that no label is on another line or an arrowhead, no line runs through a flow step or badge, no line turns on another one, and no two lie on each other. The last two cannot hold in dense graphs: 30 lines at one icon have seven places to end.

Second on the left, now on the right. In the payments diagram, step 2 seemed to lead from the API Gateway to the SQS endpoint, as its line and that of the endpoint turned at the same place. The tiers of the other one are in their order now:

![Payments, detail](./img/layout-gallery-aws-payments-processing.png)
![Azure three tiers](./img/layout-gallery-azure-three-tier.png)

First on the left, now on the right:

![EKS](./img/layout-gallery-aws-eks-karpenter.png)
![WordPress](./img/layout-golden-aws-wordpress.png)
![A web shop, example 02](./img/layout-example-02-shop.png)
![SaaS](./img/layout-gallery-aws-saas-multi-tenant.png)
![Azure scale sets](./img/layout-gallery-azure-vm-scale-set-web.png)
![GKE](./img/layout-gallery-gcp-gke.png)

What got worse:

- `azure-web-app` has four crossings instead of three.
- A page in two columns can have an empty corner, as in `azure-vm-scale-set-web`, and lines from one column to the other are long.
- In `azure-three-tier` one line crosses another, where none did while the tiers were side by side.
- Graphs in which everything is linked to everything have more crossings, as fewer lines lie on each other: with 900 lines 55,000 instead of 31,000, and 25,000 pairs on each other instead of 68,000. Neither can be read.
- Three nodes are still away from the side where their lines lead, one of them in each of the two WordPress pictures.
- `patterns/aws-static-website` is 1.64 times as high as wide. It is small, so it stays in one column.

### Speed

`BenchmarkReroute` in `internal/layout/adjust`, networks of 18 boxes in rows, all lines left to the router, with `GOMAXPROCS=2`:

| Boxes | First version | Now |
|---:|---:|---:|
| 115 | 34 ms | 5.5 ms |
| 457 | 230 ms | 46 ms |

These were measured before crossings got more expensive and lines were drawn again in pairs; now it is 10 ms and 33 ms. Measured one after the other in one program, with `GOMAXPROCS=2`, the median of the 126 is 14.5 ms and was 13 ms at the second acceptance test. The slowest, `wordpress`, takes 0.55 s in a benchmark and took 0.72 s. [Performance](../performance.md#layout-and-svg) has larger and denser graphs.

The search finds boxes and lines near a place through tiles, no longer opens and closes boxes for every line, and keeps its open list in slots instead of a heap. Plans share the memory of the grid.

## Compared with the reference

One person's judgement from the sheets below (reference left, gocasso with `layered` right). An overview of all 126 was made only with an earlier engine, elk. Labels, arrows and boxes are the same, except in `wordpress`, where the right side has the corrections that are on now.

**Better**

- Labels are larger on the page, and Azure's no longer lie on their icons.
- No line runs through a box it does not belong to, and labels do not cover each other or an icon.
- Google Cloud's logo is not cut off, and the footer and legend do not overlap.

**Equal**

- AWS three-zone pictures such as `wordpress`: the same familiar row, equally busy lines.
- Small graphs.

**Worse**

- Dense graphs (`wordpress`, `payments`) still take patience to trace, though less than before.
- Lines around the outside of a network can be long.
- Pages in two columns can have empty corners.
- A hub with more than four spokes gets no row of its own.

The hub of `azure-hub-spoke` is between its spokes, as in the reference.

![EKS](./img/render-gallery-aws-eks-karpenter.png)
![Payments](./img/render-gallery-aws-payments-processing.png)
![WordPress](./img/render-golden-aws-wordpress.png)
![WAF and load balancer](./img/render-patterns-aws-waf-alb.png)
![Azure hub and spoke](./img/render-gallery-azure-hub-spoke.png)
![Azure scale sets](./img/render-gallery-azure-vm-scale-set-web.png)
![Google Cloud three tiers](./img/render-gallery-gcp-three-tier.png)
![Google Cloud streaming](./img/render-gallery-gcp-streaming-bigquery.png)

## Pixels and PDF

`internal/render/raster` draws PNG, JPEG, GIF, BMP and TIFF, and PDF, from the same calls as SVG. It needs no cgo and no other program.

`canvas` turns the calls into filled and stroked outlines, glyphs and icons. A `pen` draws those: `pixels` on a picture, `sheet` on a page. Text is shaped with the bundled Liberation Sans, as it was when it was measured.

**Speed.** `nested-modules` (8601 x 4732), the largest input, on an Apple M2 with two threads: PNG 1.9 s, JPEG 1.6 s, PDF 0.1 s. The benchmark's process peaked at 440 MB for PNG and 120 MB for PDF.

![PNG at the default size](../../docs/img/raster-gcp-three-tier.png)

Detail of a larger diagram, first PNG, then PDF drawn by Poppler:

![PNG](./img/raster-png-detail.png)
![PDF](./img/raster-pdf-detail.png)

### Formats of the reference that we do not have

### Why not tdewolff/canvas

Spike S2 chose this library, and a first version used it (commit `4a6c3b3d28c0`). It was replaced because:

- its core links `srwiley/scanx`, which has no licence file; `span.go` in it states no licence at all, so we may not distribute it;
- it writes the current time into every embedded font, so PDF files differed from one second to the next, and it cannot leave out the creation date;
- it added 3.3 MB to the program and 21 modules, among them a TeX engine and an X11 client. Our own code adds 0.3 MB and no module.

The area of shapes is computed by `golang/freetype/raster` (FreeType License or GPL 2 or later). On the four recorded pictures no pixel of the two versions differs by more than 9%.

## draw.io

### Shapes

The first that draw.io has is used: correction for the type (AWS), shape for the type, shape for the icon file, our icon embedded, blue rectangle. A name that draw.io does not know is skipped; the reference writes it and nothing shows.

[//]: # (draw.io coverage, written by go test ./internal/render/drawio -run Coverage -update)
| | Types with an icon | native | embedded | rectangle | Types drawn in the tests | native | embedded | rectangle |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| AWS | 488 | 462 | 26 | 0 | 157 | 142 | 15 | 0 |
| Azure | 267 | 261 | 6 | 0 | 102 | 98 | 4 | 0 |
| Google Cloud | 272 | 267 | 5 | 0 | 103 | 98 | 5 | 0 |

Embedded in the tests: `aws_bedrockagentcore_agent_runtime_endpoint`, `aws_bedrockagentcore_agent_runtime`, `aws_bedrockagentcore_api_key_credential_provider`, `aws_bedrockagentcore_evaluator`, `aws_bedrockagentcore_gateway_target`, `aws_bedrockagentcore_gateway`, `aws_bedrockagentcore_memory_strategy`, `aws_bedrockagentcore_memory`, `aws_bedrockagentcore_oauth2_credential_provider`, `aws_bedrockagentcore_online_evaluation_config`, `aws_bedrockagentcore_workload_identity`, `aws_iot_certificate`, `azurerm_monitor_autoscale_setting`, `tv_aws_iot_sensor`, `tv_azurerm_client`, `tv_azurerm_database`, `tv_azurerm_server`, `tv_blank`, `tv_gcp_client`, `tv_gcp_database`, `tv_gcp_iot_device`, `tv_gcp_server`, `tv_gcp_users_icon`, `tv_karpenter`.

[//]: # (end of draw.io coverage)

### Lines

Lines use `orthogonalEdgeStyle` **with** the way points of our layout and fixed ends. They belong to the smallest container around both ends, as in lines drawn by hand, so the way points move with it. We tried four ways in draw.io's own engine, on four gallery graphs. The numbers are lines through an icon they have nothing to do with, summed over the four; for the moves, over the averages per move.

| | as opened | a resource moved by (30, 20) | by (260, 180) | a container moved by (200, 150) |
|---|---:|---:|---:|---:|
| **Way points, fixed ends** | **0** | **0.1** | 3.4 | **4.9** |
| Way points, free ends | 0 | 0.2 | 3.0 | 7.7 |
| No way points, fixed ends | 31 | 30.6 | 33.2 | 31.9 |
| No way points, free ends (the reference) | 60 | 60.4 | 60.2 | 55.5 |

### Changed from the reference

| Reference | gocasso |
|---|---|
| Containers side by side on the page (KW-51) | Nested |
| Every subnet green (KW-54) | Public green, private blue |
| Every line `#7B8894` (KW-54) | Colour and width of the line: Google Cloud black, peerings purple and thick |
| `AWSAccount` and `OnPrem` lose the AWS look, because the table's keys are other names | They have it |
| Shape names with two dots repaired, unknown names written | Repaired; unknown names skipped |
| Blank picture for a type without an icon | Rectangle |
| VPC caption `#AAB7B8`, draw.io's default | Dark, as in the other formats |
| Footer as a line below the title | The table of the other formats |

### Checking a file

The tests check structure: parents, areas, ends, way points and IDs in all 126 diagrams. By hand, in December 2026, all 126 were also loaded in draw.io's web viewer (`viewer-static.min.js`) in Chrome: it knew every stencil, kept every way point to within a pixel, and moved everything in a container with it. That is draw.io's drawing engine, not its editor. For the editor, open a file in the desktop program or at app.diagrams.net and check that

1. no icon is an empty square, and the VPC, subnets and accounts have their corner icon;
2. dragging a VPC by its border takes everything in it along, and lines stay attached;
3. moving one resource leaves its lines at right angles, with their numbers and labels on them;
4. double-clicking a caption or label edits plain text;
5. *Edit > Undo*, saving and opening again change nothing.

## The interactive page

`internal/render/html` writes one HTML file around the SVG: `gocasso html`, or `draw --format html`. It is a port of TerraVision's page, with other data.

| Part | Where |
|---|---|
| Template, styles, script, D3 7.9.0 | `internal/render/html/assets`, embedded in the binary |
| Data | `data.go`; JSON in `<script type="application/json" id="ui-data">` |
| Facts from a state or a scanner | [Overlays](../../docs/guide/overlays/marks.md) |

- **Keys.** `items` in the data has one entry for every `node`, `cluster` and `edge` in the SVG, by `id`; `-title` and `-label` groups belong to the same entry. `resources` has all resources of the code by Terraform address, also those that are not drawn. IDs of the page itself start with `ui-`.
- **Safety.** Text from the input reaches the page only as text nodes. The JSON has `<`, `>`, `&`, U+2028 and U+2029 escaped. A Content-Security-Policy allows just this page's own style and scripts, by hash, and no network. There are no scripts or styles in attributes; keep it that way, or the policy blocks them.
- **Secrets** are left out by default: see [Overlays](../../docs/guide/overlays/secrets.md).
- **Graph files** make a page too. TerraVision refuses them because they have no attributes to inspect. Search, zoom, connections, flows, `--state` and `--findings` are useful without them, so gocasso writes the page and says in the details that there are none. `--security` still needs a plan.

| TerraVision 0.60.0 | gocasso |
|---|---|
| Plan values with secrets in clear, `user_data` decoded | Hidden, unless `--show-sensitive` |
| `--state` gives counted resources no values and reports them as missing | Matched |
| Every `true` outside a short list is "known after apply" | The plan's `after_unknown` decides |
| Details of one of the resources that a node stands for | Of all of them |
| A finding on a resource that is not drawn can land on the only drawn one of its type | Only if that one is not a resource of its own |
| Sensitive paths into lists and maps of a state file are ignored | Hidden |
| The file name gets `-azure` or `-gcp`, but nothing for AWS | Ends in the provider for all three, as in `page-aws.html`, unless `--outfile` has an extension. Never for a graph file |
| Its name and logo on the page | Left out |

Tests: `go test ./internal/render/html`; `-short` leaves out the 41 golden cases, `-update` rewrites `testdata/render/html`.

## Tools and tests

```sh
go run ./tools/gallery -o DIR                          # draw everything, print the scores
go run ./tools/gallery -o DIR -png -sheets -reference REF
tools/gallery/reference draw -o REF                    # the reference's pictures; needs Graphviz
tools/gallery/reference record                         # rewrite testdata/render/reference.json.gz
go test ./internal/engine -run Geometry -update        # rewrite testdata/render/geometry
go test -tags elk ./internal/engine -run Geometry/elk -update   # rewrite testdata/render/geometry-elk
go test -tags elk,graphvizwasm ./internal/layout ./internal/engine   # the optional engines too
go test ./internal/render/raster -run Pictures -update # rewrite testdata/render/raster
go test ./internal/render/raster -run 'SVG|PDF|Sizes' -all    # every input, not four
go test -tags visual -run Visual ./internal/render/raster     # compare with librsvg and Poppler
```

Recorded pictures and geometry that depend on enrichment, and so on which [corrections](../../docs/reference/corrections.md) are on, are those whose names start with `golden-` in `testdata/render/geometry`, `geometry-elk`, `raster` and `drawio`. Those of `gallery-` and `patterns-` come from graph files and do not.

Look at the pictures before you commit new geometry files. The annotation files in `testdata/render/annotations` are copies from TerraVision 0.60.0; see the [credits](https://github.com/0xnyn/gocasso/blob/main/CREDITS.md).

## Wording before the site was reorganised

These passages were reworded or cut on the site. They are kept here as they were.

- A test checks all this for all our inputs, in the three name modes.
- `Box.Label`, and with it the description in SVG and the page's search, has the whole label.

Our own engine, `internal/layout/layered`, in plain Go without a library

We left that out because it was not needed to get below the numbers aimed at, and because a trunk that others join is easily misread.

: draw.io draws its own, by its own order of lines, so the formats would differ, and in a dense picture with lines 8 to 16 points apart they are one more thing to look at.

| Security group (`Badge`) |

| SVG, pixels, PDF | Drawn by `render.Draw`; in SVG the title is a tooltip |

| HTML | `Renderer.Signs` has the marks of each overlay by its ID. The page shows

**Size.** `RenderOptions.Scale` is relative

The largest of our inputs has 41 megapixels, the median 11.

(`raster.SystemFontDirs`)

`FontDirs` with an empty list turns the search off.

, as in the reference.

[Rendering](../../docs/workflows/drawio/file.md) has the details.

(`internal/render/drawio`)

In the reference no container is in another (KW-51).

Where lines cross, they do so at right angles, and no bend of either is there. There are no small bridges at crossings: draw.io draws its own, by its own order of lines, so the formats would differ, and in a dense picture with lines 8 to 16 points apart they are one more thing to look at.

A Terraform graph is sorted when enrichment finishes, so its earlier order does not matter. In a graph file the order of nodes is the author's and does influence the layout. Positions are rounded to 1/100 point, but identical files on different processors have not been checked.
