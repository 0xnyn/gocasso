# gocasso graph format

gocasso draws a cloud architecture diagram from a plain JSON file, without Terraform code or cloud credentials. The format is TerraVision's TVG 1.0, unchanged: files made for one work in the other. The schema is [graph.schema.json](graph.schema.json).

## The format in one paragraph

A graph is a JSON object. Each key is a **node address**, `<type>.<name>`, where `<type>` is a Terraform resource type such as `aws_lambda_function`, `azurerm_key_vault` or `google_cloud_run_service`, and `<name>` is any label you like. Each value is the **list of node addresses that node connects to or contains**.

```json
{
  "tv_aws_users.users": ["aws_cloudfront_distribution.cdn"],
  "aws_cloudfront_distribution.cdn": ["aws_s3_bucket.static_site", "aws_alb.api"],
  "aws_vpc.main": ["aws_subnet.public~1", "aws_subnet.private~1"],
  "aws_subnet.public~1": ["aws_alb.api"],
  "aws_subnet.private~1": ["aws_lambda_function.orders"],
  "aws_alb.api": ["aws_lambda_function.orders"],
  "aws_lambda_function.orders": ["aws_dynamodb_table.orders", "aws_sqs_queue.events"]
}
```

## Files and commands
<!-- guide: skip -->

Save graphs with the extension `.tvg.json`. Any other name that ends in `.json` works too.

```bash
gocasso validate architecture.tvg.json
gocasso draw --source architecture.tvg.json --format png,svg,drawio --title "Order Platform - Production"
```

Neither command needs any other program installed.

## Rules

1. **Node address** = `<type>.<name>`. The type picks the icon; an unknown or misspelt type draws a blank icon and gives a warning. [node-types.md](node-types.md) lists all types. Pick the specific type where Terraform has a generic one, because a graph has no attributes to refine it:
    - AWS: `aws_alb` or `tv_aws_nlb`, not `aws_lb`; `aws_ecs_fargate` for ECS on Fargate, not `aws_ecs_service`; `tv_aws_rds_postgres`, `tv_aws_rds_mysql`, `tv_aws_rds_sqlserver`, `tv_aws_rds_oracle`, `tv_aws_rds_mariadb`, `tv_aws_rds_aurora`, `tv_aws_rds_aurora_postgres` or `tv_aws_rds_aurora_mysql`, not `aws_db_instance`; `aws_eks_cluster` for an EKS cluster, not `aws_eks_service`, which is no resource and is labelled "EKS Service".
    - GCP: `tv_google_sql_postgres` or `tv_google_sql_mysql` where the engine of Cloud SQL is known, else `google_sql_database_instance`.
2. **Connections and containment.** If the source node is a container, its targets are drawn *inside* it. Otherwise an arrow is drawn from source to target. Container types:
    - AWS: `aws_vpc`, `aws_subnet`, `tv_aws_az`, `aws_security_group`, `aws_autoscaling_group`, `aws_appautoscaling_target`, `aws_group`, `aws_account`, `tv_aws_region`, `tv_aws_onprem`. An autoscaling group or security group reads like a service but is a box with its instances inside.
    - Azure: `azurerm_resource_group`, `azurerm_virtual_network`, `azurerm_subnet`, `azurerm_group`, `tv_azurerm_region`, `tv_azurerm_zone`, `tv_azure_onprem`, `tv_azure_entra` (Microsoft Entra ID, for `azuread_*` users, groups, app registrations, service principals and policies, which belong to the tenant and not to a resource group; managed identities, `azurerm_user_assigned_identity`, stay in their resource group).
    - GCP: `google_project`, `google_compute_network`, `google_compute_subnetwork`, `google_container_cluster`, `google_container_node_pool`, `google_compute_instance_group`, `google_compute_firewall`, `tv_gcp_region`, `tv_gcp_zone`, and the group boxes of rule 5. Some read like services: `google_container_cluster.gke` → `google_sql_database_instance.db` draws Cloud SQL *inside* the GKE box. `tv_gcp_k8s_pod` is a box too; draw a workload or pod as an icon with `tv_gcp_k8s_workload.<name>`, inside its node pool.

    To show a connection to a container, point the arrow at a node inside it.
3. **Leaf nodes** that only appear as targets may be left out as keys.
4. **Numbered copies.** Append `~1`, `~2`, ... to make distinct instances that share a name, typically one per availability zone. Always target the copies: the bare name next to its copies can be drawn as an extra node.
5. **External actors** and systems that Terraform does not create:
    - AWS: `tv_aws_users`, `tv_aws_internet`, `tv_aws_mobile_client`, `tv_aws_iot_sensor`, and AWS's general icons (`tv_aws_user`, `tv_aws_office_building`, `tv_aws_email`, `tv_aws_document`, `tv_aws_git_repository`, `tv_aws_generic_application`, `tv_aws_chat`, `tv_aws_alert` and the other `tv_aws_*` types). In a hybrid design, put `tv_aws_server`, `tv_aws_database` and `tv_aws_client` (a workstation) in a `tv_aws_onprem` box with the router, an `aws_customer_gateway`. Direct Connect runs `aws_customer_gateway` → `aws_dx_connection` → `aws_dx_gateway` → `aws_ec2_transit_gateway`; a site-to-site VPN runs `aws_customer_gateway` → `aws_vpn_connection` → the transit gateway.
    - Azure: `tv_azurerm_users`, `tv_azurerm_internet`. On site: `tv_azurerm_server`, `tv_azurerm_database`, `tv_azurerm_client` and `tv_azurerm_iot_device` in a `tv_azure_onprem` box with its `azurerm_local_network_gateway`.
    - GCP: `tv_gcp_users_icon`. On site: `tv_gcp_server`, `tv_gcp_database`, `tv_gcp_client` and `tv_gcp_iot_device` in a `tv_gcp_onprem` box. `tv_gcp_users`, `tv_gcp_onprem` and `tv_gcp_external_saas` are boxes, not icons, and there is no internet icon: draw a third-party API as a `tv_gcp_server` inside a `tv_gcp_external_3p` or `tv_gcp_external_saas` box, which is drawn outside the Google Cloud frame.
6. **Regions and zones** are containers:
    - AWS: `tv_aws_region`, `tv_aws_az`.
    - Azure: `tv_azurerm_region`, `tv_azurerm_zone`. A region holds virtual networks or hubs. A resource group is not regional: draw it inside a region only when all of its resources are there.
    - GCP: `tv_gcp_region`, `tv_gcp_zone`.
7. **Modules.** A prefix `module.<name>.` is accepted but draws no boundary. Leave it out when you write a graph by hand.
8. **One provider per graph.** A graph that mixes `aws_*`, `azurerm_*` and `google_*` (including their `tv_*` types) is refused. Draw one diagram per provider.
9. **Labels and title.** Names become labels: `aws_sqs_queue.order_events` reads "SQS Queue Order Events". Use lowercase snake_case; hyphens and capitals are mangled. The graph cannot hold a title: pass `title` to the MCP tools or `--title` to the command.
10. **Flows and attributes.** Numbered steps drawn as badges, with a legend, show how a request or data moves. Pass `flows` to the MCP tools, or put a `flows:` section in a YAML file and use `--annotate <file>`: `{"order": {"description": "A customer places an order", "steps": [{"resource": "tv_aws_users.users", "detail": "Customer opens the app"}, {"resource": "aws_alb.api~1 -> aws_ecs_fargate.app~1", "detail": "Request routed to a task"}]}}`. A step names a node, or an arrow as `<node> -> <node>` in either direction. Name the numbered copy, never the bare name. Steps on containers, missing nodes or missing arrows draw no badge and give a warning. Steps are numbered across all flows, in order. Some clients sort object keys, so put the whole path in one flow, or prefix flow names with `1_`, `2_`.

    Networks and subnets show their address range. Give realistic ones with `attributes` in `render_graph` or `update:` in the annotation file:
    - AWS: `{"aws_subnet.public~1": {"cidr_block": "10.0.1.0/24"}}`, on `aws_vpc` and `aws_subnet`.
    - Azure: `{"azurerm_virtual_network.main": {"address_space": "10.0.0.0/16"}, "azurerm_subnet.app": {"address_prefixes": "10.0.1.0/24"}}`.
    - GCP: `{"google_compute_subnetwork.app": {"ip_cidr_range": "10.0.1.0/24"}}`.

    With a graph, an annotation file may have every section except `add`, `remove` and `disconnect`: change the graph itself instead.
11. **Edge labels.** A few words on an arrow say what the connection does. Pass `edge_labels` to the MCP tools as `{"aws_lambda_function.api -> aws_dynamodb_table.orders": "Reads orders"}`, or use the annotation file's `connect:` section (`connect: {aws_lambda_function.api: [{aws_dynamodb_table.orders: Reads orders}]}`). Either direction names the arrow. A label never adds an arrow: one on a missing arrow, or on an arrow to a container, is not drawn and gives a warning.

## Drawn as written

Nothing is added, moved, grouped or merged. A few drawing rules explain most surprises:

- **Shared services have no arrows**, because almost everything talks to them and the lines would cover the diagram:
    - AWS: `aws_cloudwatch_log_group`, `aws_ecr_repository`, `aws_acm_certificate`, `aws_kms_key`, `aws_ssm_parameter`, `aws_efs_file_system`, `aws_eip`. List them in `aws_group.shared_services` to draw them together in a box; otherwise they float on their own. `aws_ecs_service` and `aws_alb` keep their arrows to a shared service.
    - Azure: `azurerm_key_vault`, `azurerm_monitor`, `azurerm_log_analytics_workspace`, `azurerm_container_registry`, `azurerm_storage_account`. List them in `azurerm_group.shared_services` to draw them together in a box. Arrows from an identity (`azurerm_user_assigned_identity`, `azuread_service_principal`, `azuread_group`, `azuread_user`) are permissions: they are dashed, and drawn even into a shared service. Draw a role assignment as such an arrow with the role as its label (`"azurerm_user_assigned_identity.app -> azurerm_key_vault.secrets": "Key Vault Secrets User"`), not as an `azurerm_role_assignment` node.
    - GCP: `google_kms_key_ring`, `google_logging_project_sink`, `google_monitoring_dashboard`, `google_container_registry`, `google_secret_manager_secret`.
- **Arrows to a container are not drawn.** Point at a node inside it.
- **A node sits in one container.** Each name is drawn once. A resource that spans several containers needs a numbered copy in each: `aws_alb.web~1` in `aws_subnet.public~1`, `aws_alb.web~2` in `aws_subnet.public~2`. List a node only in the innermost box it belongs to, not also in the network or resource group around it. If a warning says that a node is listed in two boxes, use numbered copies when the boxes sit side by side, and keep only the inner listing when one is inside the other.
- **Network-attached services go in their subnet**, never at the top level, and no subnet that the design uses stays empty:
    - AWS: a Lambda function in a VPC, an interface endpoint.
    - Azure: a Function App or App Service with VNet integration (in its integration subnet), a private endpoint.
    - GCP: a Cloud Run service with Direct VPC egress, a Private Service Connect endpoint.
- **Arrows follow the real path.** When traffic passes through a private endpoint, VPC endpoint, NAT gateway, proxy, firewall or load balancer, draw source → intermediary → destination, without a direct arrow. Flow steps name the same hops.
- **Zones follow the cloud**:
    - AWS: a subnet belongs to one availability zone (`tv_aws_az` holds `aws_subnet`), so a resource that spans zones gets one numbered copy in each zone's subnet: load balancers, NAT gateways, ECS or EC2 tiers, Multi-AZ databases.
    - Azure: a subnet spans the zones. Draw zone-redundant services (Application Gateway, NAT gateway, load balancers) once in their subnet, and per-zone instances in `tv_azurerm_zone` boxes inside the subnet.
    - GCP: a subnet spans the region's zones. Draw regional services (load balancers, managed instance groups, Cloud NAT) once, and per-zone instances in `tv_gcp_zone` boxes inside the subnet.
- **Peerings are lines between networks.** List the peering in its own network and have it list the network it connects to:
    - AWS: `"aws_vpc.a": ["aws_subnet.a", "aws_vpc_peering_connection.a_to_b"]`, `"aws_vpc_peering_connection.a_to_b": ["aws_vpc.b"]`.
    - Azure: the same with `azurerm_virtual_network_peering`.
    - GCP: the same with `google_compute_network_peering`.
- **Two-way connections** draw one line with an arrowhead at each end, when A lists B and B lists A. Otherwise list only the main direction.
- **Nesting is literal.** Keep edge services (CDN, DNS, API gateway, web firewall) and external actors at the top level. A container with nothing in it is an empty frame; `google_container_node_pool` is one, and belongs in its `google_container_cluster`. Of two containers only one can list the other.

## Examples
<!-- guide: skip -->

| Example | Provider | File |
|---|---|---|
| Three-tier web app: CloudFront with an S3 site, load balancer, Auto Scaling group across two zones, Aurora PostgreSQL, ElastiCache | AWS | `examples/gallery/three-tier-web.tvg.json` |
| Event-driven orders with Lambdas in a VPC: API Gateway with WAF and Cognito, SQS, SNS, Kinesis, Glue, Athena | AWS | `examples/gallery/aws-event-driven.tvg.json` |
| Hybrid multi-account network: a data centre on Direct Connect and VPN, a transit gateway, inspection and egress VPCs | AWS | `examples/gallery/aws-multi-account-network.tvg.json` |
| Three-tier web app: Front Door with WAF, Application Gateway, Container Apps across two zones, Azure SQL | Azure | `examples/gallery/azure-three-tier.tvg.json` |
| Customer portal: Front Door over Private Link to App Service, Function Apps, private endpoints | Azure | `examples/gallery/azure-web-app.tvg.json` |
| Three-tier web app: HTTPS load balancer with Cloud Armor, a managed instance group across two zones, Cloud SQL, Memorystore | GCP | `examples/gallery/gcp-three-tier.tvg.json` |
| Serverless API: Cloud Run and Cloud Functions with Direct VPC egress, Private Service Connect, Pub/Sub, BigQuery | GCP | `examples/gallery/gcp-serverless-api.tvg.json` |

`examples/gallery/index.json` lists all 59 designs, each with an annotation file for its title, address ranges, arrow labels and flows. `examples/patterns/index.json` lists 26 smaller graphs that TerraVision made from real Terraform.
