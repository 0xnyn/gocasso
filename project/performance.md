# Performance

How long gocasso takes on large plans, where the time goes, and a proposed budget. Terraform's own time is not in here, nor is reading its output.

Measured on 2026-12-23 on an Apple M2 with 16 GB, Go 1.27.5, `GOMAXPROCS=2`. Each number is **one** run, so take them as orders of magnitude. The steps are those that are byte-for-byte equal to TerraVision's; the corrections of `internal/enrich/corrections.go` were off.

## Enrichment

| Input | Resources | Nodes after | Time | Allocated in total | Allocations | Largest steps |
|---|---:|---:|---:|---:|---:|---|
| golden `aws/wordpress`, measured earlier that day | 74 | 76 | 24 ms | 9 MB | 0.13 M | 02: 14 ms |
| golden `aws/nested-modules`, the one with the most nodes, measured earlier that day | 123 | 120 | 29 ms | 18 MB | 0.28 M | 02: 8 ms, 10: 7 ms |
| made up | 510 | 828 | 0.39 s | 48 MB | 0.87 M | 12: 0.29 s, 10: 0.06 s |
| made up | 1,020 | 1,644 | 1.7 s | 179 MB | 3.1 M | 12: 1.3 s, 10: 0.3 s |
| made up | 2,010 | 3,228 | 8.0 s | 681 MB | 11.6 M | 12: 6.0 s, 10: 1.8 s |
| made up | 5,010 | 8,028 | 91 s | 5.2 GB | 70 M | 12: 65 s, 10: 25 s |

"Allocated in total" is what the garbage collector has to clean up, not what is in use: the process stayed at 62 MB for 2,010 resources. Recording for `explain` adds 1% to 2% of memory and no time that one run could show.

The made-up projects are calls of one module: a VPC with four subnets in two zones, a load balancer, four servers, a database, and some services; 30 resources each. Real projects of this size have other shapes. See `internal/bench/synthetic.go`.

## Layout and SVG

The default engine is `layered`. ELK and Graphviz are only in programs built with their tags.

| `layered`, `GOMAXPROCS=2`, one run each | Nodes | Time | Allocated | Process at most |
|---|---:|---:|---:|---:|
| 510 resources | 828 | 0.85 s | 0.21 GB | 137 MB |
| 1,020 resources | 1,644 | 3.0 s | 0.50 GB | 296 MB |
| 2,010 resources | 3,228 | 16.8 s | 1.2 GB | 702 MB |

An earlier version of `layered` took 1.32 s and allocated 0.52 GB for 510 resources.

What made the difference: the search for a way keeps its open places in one list instead of one for each range of costs, which was most of the memory; what it knows about a place is together in memory; it gives up as soon as nothing better than the line there is can be found; and above 300 boxes it routes all lines once instead of twice, and leaves the rest to the improvements.

Up to 150 lines and 300 boxes, `layered` routes the lines of up to 37 arrangements and takes the best, up to four at a time; `aws/wordpress`, the slowest of our inputs, takes 0.55 s with two processors, and half of them less than 15 ms. Above that it compares two or three without routing.

### Dense graphs

Every one of n servers is linked to every one of n queues. `GOMAXPROCS=2`, one run each, SVG:

| Lines | Second acceptance test | Now | Allocated now |
|---:|---:|---:|---:|
| 400 | 1.5 s | 0.6 s | 43 MB |
| 900 | 9.0 s | 2.0 s | 87 MB |
| 1,600 | 36 s, measured by the test | 5.3 s | 153 MB |

Three quarters of the time went into swapping the ends of lines at one side of a box: each pair of ends was rated against all lines near by. Now only pairs that cross, touch or run beside each other are, and at most 8,000 of them; most of the lines near by are ruled out by their area. What the search for ways may look at has a limit too. All limits are counts, not times, so the picture is the same on every machine.

What takes longer than `--timeout` ends with the best picture there is by then: see [Time limit](../docs/guide/shape/layout.md#time-limit). `TestDeadline` draws 3,600 and 10,000 lines with a limit of 2 s; both take less.

A PNG of such a picture takes longer than an SVG: with 3,600 lines the drawing of the pixels alone is more than half a second, so a `--timeout` of 3 s ends with an error for PNG and with a simpler picture for SVG.

## Hotspots

Twice the size takes four to five times as long, in enrichment and in layout. The worst first:

| Where | Share | Why | What would help |
|---|---|---|---|
| Step 12, `create_multiple_resources` | About three quarters of enrichment | For each copy, and each of its links, it goes through every link of the graph | An index from a node to its parents, kept up to date by the step |
| Step 10, `handle_special_resources` | 15% to 27% | The same search, from the AWS handler for security groups | The same |
| Layout, the search for the ways of lines | Not profiled again | The space that it searches grows with the page | |

Splitting the same names again for each link was 95% of the memory once; 1,020 resources allocated 3.8 GB then and 179 MB now.

## Budget

A proposal, there to notice regressions; "goal" is what would be good enough not to think about it.

| Resources | Enrichment, now | Enrichment, goal | Layout and SVG, now | Layout and SVG, goal |
|---:|---:|---:|---:|---:|
| 100 | 0.1 s | 0.1 s | 0.3 s | 0.3 s |
| 500 | 1 s | 0.2 s | 2 s | 2 s |
| 2,000 | 15 s | 2 s | 30 s | 10 s |
| 5,000 | 3 min | 10 s | none | 60 s |

Memory in use: under 1 GB at 2,000 resources.

`TestBudget` in `internal/bench` holds a part of it on every test run: enrichment of 510 made-up resources may allocate 150 MB and take a minute. It is 48 MB now. Memory is what it really tests, as that is the same on every machine.

## Measure

One at a time; the large ones take minutes:

```sh
go test ./internal/bench -run '^$' -bench 'Pipeline/2000$' -benchtime 1x
go test ./internal/bench -run '^$' -bench 'Render/layered/1000$' -benchtime 1x -cpuprofile cpu.out
go test ./internal/bench -run '^$' -bench Dense -benchtime 1x
GOCASSO_BENCH_LARGE=1 go test ./internal/bench -run '^$' -bench 'Pipeline/5000$' -benchtime 1x
```

`BenchmarkPipeline` also reports the milliseconds of each step that takes more than 1%.
