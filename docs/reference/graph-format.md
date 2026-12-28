---
title: "Graph file format"
description: "The rules of a .tvg.json file."
---

A graph file is JSON that names nodes and what they contain or point at. [Write one by hand](../guide/inputs/graph-file.md) for an example.

## The rules

1. **The file is one object.** Each key is a node, and its value is a list of nodes. A node that only appears in lists needs no key.
2. **A node is `<type>.<name>`.** The type picks the icon. The name becomes the label: `aws_sqs_queue.new_orders` reads "SQS Queue New Orders". Use lower case and underscores.
3. **A container holds what it lists.** All other nodes have an arrow to what they list.
4. **`~1`, `~2` make copies**, such as one load balancer in each of two subnets. If you use them, use them everywhere: `aws_alb.web` beside `aws_alb.web~1` is another node.
5. **One cloud for each file.** `aws_*` and `azurerm_*` in one file are an error.

## Containers

| Cloud | Types |
|---|---|
| AWS | `aws_vpc`, `aws_subnet`, `tv_aws_az`, `tv_aws_region`, `aws_account`, `aws_security_group`, `aws_autoscaling_group`, `aws_appautoscaling_target`, `aws_group`, `tv_aws_onprem` |
| Azure | `azurerm_resource_group`, `azurerm_virtual_network`, `azurerm_subnet`, `tv_azurerm_region`, `tv_azurerm_zone`, `azurerm_group`, `tv_azure_onprem`, `tv_azure_entra` |
| Google Cloud | `google_project`, `google_compute_network`, `google_compute_subnetwork`, `tv_gcp_region`, `tv_gcp_zone`, `google_compute_instance_group`, `google_compute_firewall`, `google_container_cluster`, `google_container_node_pool`, `tv_gcp_logical_group` |

Some read like services: a node that `google_container_cluster.main` lists is drawn **in** the cluster.

- List a node only in the innermost container that it is in, not in the VPC as well as the subnet.
- **An arrow to a container is not drawn.** Point at something in it. `validate` warns about this.
- A container with nothing in it is an empty frame. So is a GKE node pool: `google_container_node_pool` is a container, in the `google_container_cluster` that lists it.
- Of two containers only one can list the other. If both do, the outer kind is drawn around the other, and `validate` warns.
- On AWS a zone holds subnets. On Azure and Google Cloud a subnet holds zones.

## The right type

A Terraform resource has attributes that say what it is. A graph file has none, so the type has to:

| For | Write | Not |
|---|---|---|
| Application or network load balancer | `aws_alb`, `tv_aws_nlb` | `aws_lb` |
| ECS on Fargate | `aws_ecs_fargate` | `aws_ecs_service` |
| A database of RDS | `tv_aws_rds_postgres`, `tv_aws_rds_mysql`, `tv_aws_rds_aurora` and others | `aws_db_instance` |
| An EKS cluster | `aws_eks_cluster` | `aws_eks_service`, which is labelled "EKS Service" |
| Cloud SQL | `tv_google_sql_postgres`, `tv_google_sql_mysql` | |

[All types](https://github.com/0xnyn/gocasso/blob/main/assets/skill/gocasso-cloud-diagrams/references/node-types.md) are in a list. One that is not there is drawn without an icon, and `validate` suggests similar ones.

## People and other systems

| Cloud | Types |
|---|---|
| AWS | `tv_aws_users`, `tv_aws_internet`, `tv_aws_mobile_client`; in a `tv_aws_onprem` box `tv_aws_server`, `tv_aws_database`, `tv_aws_client` |
| Azure | `tv_azurerm_users`, `tv_azurerm_internet`; in a `tv_azure_onprem` box `tv_azurerm_server`, `tv_azurerm_database` |
| Google Cloud | `tv_gcp_users_icon`; in a `tv_gcp_onprem` box `tv_gcp_server`, `tv_gcp_database` |

## What is not drawn as you may expect

**Shared services have no arrows.** Nearly everything talks to log groups, keys, registries, certificates and, on Azure, Key Vault and storage accounts, and the lines would hide the rest. List them in `aws_group.shared_services` or `azurerm_group.shared_services` to put them in a box.

**Two-way arrows** are drawn if A lists B and B lists A. List only the main direction.

**Peerings are lines between networks.** The network lists the peering, and the peering lists the other network.

## Title, labels and steps

These go into an [annotation file](../guide/shape/annotations.md), named with `--annotate`. For a graph file it can label arrows, set address ranges and add numbered steps, but not add or remove nodes.
