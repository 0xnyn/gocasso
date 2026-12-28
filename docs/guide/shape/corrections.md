---
title: "What gocasso corrects by default"
sidebarTitle: "Corrections"
description: "Where gocasso draws differently from what a tool that trusts names would draw, and how to switch that off."
---

gocasso follows rules that have known mistakes, and corrects them by default: two arrows for one dependency, guesses that look like resources, two load balancers shown as one. Use this page when a diagram is not what you expect, or when you want a correction off.

```sh
gocasso corrections
```

This lists them all; the same list is in the [corrections reference](../../reference/corrections.md).

## Three examples

An arrow points from what depends to what it depends on. Left: without the correction KW-03. Right: with it.

![The same architecture without and with KW-03](./img/corrections-kw-03.png)

Each resource has its own node. Without KW-05 an "ELB Service" that nobody declared appears:

![The same architecture without and with KW-05](./img/corrections-kw-05.png)

Resources that are made up, such as the log group of every function, are marked, and not exported. Without KW-07 they look like the rest:

![The same architecture without and with KW-07](./img/corrections-kw-07.png)

## The differences you are most likely to see

Each can be switched off by itself, with the flag in the last column; `--compat terravision` switches off all.

| What you see | Without the correction | To have it back |
|---|---|---|
| An arrow points from what depends to what it depends on: a function to its role, a machine to its database | Some types are always the start of an arrow and others always the end | `--correction KW-03=off` |
| Two load balancers, topics or certificates are two icons, under their own names | All of a kind are one icon | `--correction KW-05=off` |
| One dependency is one arrow with one head. With KW-03 on, that already sees to it | Many arrows have two heads | `--correction KW-01=off --correction KW-03=off` |
| Guesses, such as the log group of a function, have a dashed frame and are not in the graph file | They look like resources of the code | `--correction KW-07=off` |
| The shared services box lists only what there is | It lists a group `aws_iam_group.of_services` that is nowhere | `--correction KW-08=off` |
| What a module protects with a security group is in the box of that group | The group is missing | `--correction KW-210=off` |
| A resource in several security groups is in the box of each | It is in the first one only | `--correction KW-199=off` |
| A node group is in the subnets that it names, also before they exist | It has copies in every subnet of the network | `--correction KW-23=off --correction KW-24=off` |
| An instance made with `for_each` keeps its name | It gets a number, `~1` | `--correction KW-106=off` |
| Links follow the references in the code, through modules, variables and locals | Names are searched for in text, so some links are missing and some are wrong | `--correction KW-197=off` |

## Switching them

| To | Use |
|---|---|
| Get exactly TerraVision's graph, drawn by its rules | `--compat terravision` |
| Switch one off | `--correction KW-01=off` |
| Switch several off | `--correction KW-05=off --correction KW-07=off` |
| See which ones made a difference | `--debug`, or [`explain`](./explain.md) for one resource or link |

`draw`, `html`, `graph` and `explain` take these flags. Corrections matter for Terraform code, plan files and `tfdata.json`. A graph file is taken as written; for it they only decide what is accepted, and how patterns in its annotation file are read.

`--correction` also takes `=on`, and can be repeated. `gocasso corrections --json` writes the list for programs:

```sh
gocasso corrections --json
```

`GOCASSO_COMPAT` and `GOCASSO_CORRECTIONS` do the same for all runs. If `--compat` is given, neither counts, so `--compat terravision` is always exact. `--correction` is applied after `GOCASSO_CORRECTIONS`.

## Four that were a matter of judgement

These are about what a good diagram shows, not about right and wrong. They are on by default.

| ID | What it does |
|---|---|
| KW-03 | An arrow goes from what depends to what it depends on. Exceptions: load balancers point at what they send requests to, and automatic annotations have a direction of their own |
| KW-05 | Each resource has a node of its own, which takes in only its own parts: a load balancer its listeners and target groups |
| KW-06 | A keyword such as `certificate_arn` links only resources in the same module or network |
| KW-07 | Resources that are made up, such as the log group of every function, are marked with the attribute `_inferred`, drawn in a dashed frame, and are not in the export |

## Empty containers and Kubernetes

A security group that protects nothing, or only the control plane of an EKS cluster, is not in the graph. Any other container is drawn, also if nothing is in it (KW-212): a subnet, a firewall or a VPC is a resource like others, and gets an empty frame.

**GKE.** A cluster is a box in its subnet, with its node pools as boxes in it, and its registry outside. In Terraform a node pool names its cluster, so each could be in the other. Of two containers that list each other the one that depends on the other is inside (KW-207), and if the code does not say, the inner kind by the provider's order of nesting: network, region, subnet, zone, cluster, node pool.

## Links that follow references

With the correction KW-197 links come from the references that Terraform lists in the plan's configuration, and from the syntax of the source for what the plan leaves out: the definitions of locals, dynamic, lifecycle and connection blocks, and the index of a reference. They are followed through variables, locals and module outputs, with the index: `module.net.subnet_ids[0]` is one subnet, `element(local.ips, count.index)` the one that goes with the instance. What a keyword implies (KW-06) is still searched for in the text.

It is on by default. Four other corrections build on it: a link to `x[0]` means that one (KW-111), values from data sources (KW-169), copies in subnets that come from a variable (KW-202), and labels aside, no text is searched for names any more, so KW-10, 11, 14, 18, 81, 88 and others only matter with `--correction KW-197=off`.

Data sources are followed too. Terraform's graph leaves out a link if there is another way, so a DNS record that also points at something else in its zone used to be drawn apart from the zone. KW-03, KW-210 and KW-214 read the references as well: which way an arrow goes, which security groups a resource is in, and where the routes of a subnet lead while the plan has no ids yet.

When an index cannot be worked out, such as `local.tables[split("-", each.key)[0]]`, nothing is linked, and a warning says so. The search in text does not link it either.

## Agent platforms

Amazon Bedrock AgentCore is drawn as one system. KW-198 does the same for Azure AI Foundry and for the agents of Google Cloud. It is switched off in the profile `terravision`.

| | Azure | Google Cloud |
|---|---|---|
| Box | `azurerm_group.ai_foundry`, in the resource group; one for each resource group | `tv_gcp_logical_group.vertex_ai_agents` |
| Drawn if there is | A hub, a project of a hub, or a project of an account | A reasoning engine (Agent Engine), a Dialogflow CX agent, a chat engine or an assistant |
| In the box | Hubs, projects, accounts of the kind `AIServices` or `OpenAI`, model deployments | Those, Dialogflow CX flows, playbooks, tools, webhooks and generators, search engines, data stores, and endpoints that one of them uses |
| Links turned to go from the owner | Hub to project, account to project and deployment | Agent to flow, playbook, tool, webhook and generator |
| Links added | Project to the deployments of its account, in place of the account's: a project's agents call these. Terraform does not say which one | None. The agent has no link to a tool that a playbook has one to |

Search services, key vaults, storage and identities stay outside, with the links that the code gives them. An account with deployments but without projects gets no box; the links are turned.

## Next

- [Example 10](../../examples/10-corrections-and-compat.md) shows the same plan with and without them
- [Why is this in my diagram?](./explain.md)
- [Corrections reference](../../reference/corrections.md)
- [Coming from TerraVision](../help/terravision.md)
