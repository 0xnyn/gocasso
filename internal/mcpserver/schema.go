package mcpserver

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/0xnyn/gocasso/internal/engine"
)

// Parameters are documented in the schema of each, not in the description of the
// tool: some clients, Claude Code among them, cut descriptions at 2048
// characters.
const (
	graphDoc = `Object mapping each node address to the node addresses it connects to or ` +
		`contains. Addresses are "<terraform_resource_type>.<name>", e.g. ` +
		`"aws_lambda_function.orders". Containers (aws_vpc, aws_subnet, tv_aws_az, ` +
		`azurerm_resource_group, tv_gcp_region and more) list their children. Use ` +
		`"~1", "~2" for numbered copies. External actors: tv_aws_users, ` +
		`tv_aws_internet, tv_azurerm_users, tv_gcp_users_icon and others. Leaf ` +
		`nodes may be omitted as keys. One cloud provider per graph. Drawn as ` +
		`written: arrows to containers or to shared services (log groups, ECR, ` +
		`Key Vault) are not drawn; list those in aws_group.shared_services or ` +
		`azurerm_group.shared_services. Example: {"tv_aws_users.users": ` +
		`["aws_cloudfront_distribution.cdn"], "aws_vpc.main": ["aws_subnet.app"], ` +
		`"aws_subnet.app": ["aws_lambda_function.api"], "aws_lambda_function.api": ` +
		`["aws_dynamodb_table.orders"]}`
	outfileDoc = `Output file name without extension, e.g. "three_tier". Files always go ` +
		`to the server's output folder; from a path, only the last part is used. The same ` +
		`name again replaces that diagram, unless its files were edited; without a name, ` +
		`nothing is replaced and the diagram gets a number.`
	suffixDoc   = ` For Terraform code the cloud provider is appended: "architecture" becomes "architecture-aws".`
	fontsizeDoc = "Label font size in points."
	iconsizeDoc = "Icon size in points."
	titleDoc    = `Heading shown above the diagram, e.g. "Order Platform - Production". ` +
		`Defaults to "Cloud Architecture Diagram".`
	previewDoc = "Include a preview image of the diagram in the result."
	sourceDoc  = `Terraform directory, Git URL, .tvg.json graph file or tfdata.json replay file. ` +
		`Relative paths start from the folder the server was launched in. Add //folder ` +
		`to a Git URL for a folder inside the repository, e.g. ` +
		`"https://github.com/org/repo//examples". A repository whose root is a ` +
		`reusable module plans no resources: draw a folder that uses it instead ` +
		`(examples/, an environment).`
	flowsDoc = `Optional numbered steps drawn as badges on the diagram, with a legend. ` +
		`Keyed by flow name: {"order_request": {"description": "A customer places ` +
		`an order", "steps": [{"resource": "tv_aws_users.users", "detail": ` +
		`"Customer opens the app"}, {"resource": "aws_alb.api~1 -> ` +
		`aws_ecs_fargate.app~1", "detail": "Request routed to a task"}]}}. A step ` +
		`names a node, or an arrow as "<node> -> <node>" in either direction; use ` +
		`the numbered copy (aws_alb.api~1), not the bare name. Steps are ` +
		`numbered across flows. Add flows when the user asks how requests or data ` +
		`move; otherwise offer them after delivering. Some apps sort flow names: ` +
		`use one flow, or prefix names "1_", "2_" in reading order.`
	edgeLabelsDoc = `Optional text on arrows the graph already has, to say what each ` +
		`connection does: {"aws_ecs_fargate.app~1 -> tv_aws_rds_sqlserver.db": ` +
		`"Reads orders"}. Either direction names the arrow; a label never adds ` +
		`one. Keep labels to a few words; offer them with the flows rather than ` +
		`adding them unasked.`
	attributesDoc = `Optional attributes set on nodes the graph already has, as an annotation ` +
		`file's update section sets them. Use it to give networks and subnets ` +
		`realistic CIDR ranges, shown in their box labels: ` +
		`{"aws_vpc.main": {"cidr_block": "10.0.0.0/16"}, "aws_subnet.public~1": ` +
		`{"cidr_block": "10.0.1.0/24"}}. The attribute is cidr_block for aws_vpc ` +
		`and aws_subnet, address_space for azurerm_virtual_network, ` +
		`address_prefixes for azurerm_subnet (lists allowed) and ip_cidr_range for ` +
		`google_compute_subnetwork. A label attribute replaces a node's label or ` +
		`a box's caption: {"aws_vpc.main": {"label": "Core Network"}}. Name ` +
		`numbered copies (aws_subnet.public~1); an attribute never adds a node.`
	varfileDoc = "Paths to .tfvars files; different var files can produce " +
		"different architectures from the same code."
	workspaceDoc = "Terraform workspace to select."
	annotateDoc  = "Path to a terravision.yml annotation file."
	planfileDoc  = "Path to an existing plan JSON (terraform show -json). With " +
		"graphfile, Terraform is never run and no cloud credentials are needed."
	graphfileDoc = "Path to an existing `terraform graph` DOT file."
	upgradeDoc   = "Run `terraform init -upgrade` to refresh modules."
	mockcredsDoc = "Plan AWS, Google Cloud or Azure Terraform with placeholder " +
		"credentials, for a sandbox with no cloud access. Also tried " +
		"automatically when a plan fails for lack of credentials. Data " +
		"sources that look up existing resources still need real " +
		"credentials, and so do the providers azuread and azapi."
	stackDoc = "Draw several root modules as one diagram with exact links between " +
		"them: a YAML manifest that lists each with its plan, or a folder of " +
		"Terragrunt units. It wins over source; give source the same path. A " +
		"folder with several Terragrunt units as source works the same way."
	stackPlansDoc = "Folder with a plan JSON for each Terragrunt unit, as " +
		"`terragrunt run --all --json-out-dir DIR plan` writes it. Nothing is " +
		"planned then, and no credentials are needed."
	stackMapDoc = "YAML file that says which outputs feed which units, where the " +
		"code does not: whose state a terraform_remote_state reads, for one."
	groupByDoc = "'unit' draws a box for each unit of a stack, to see who owns what " +
		"and what depends on it. Leave empty to draw resources in their networks, " +
		"whichever unit they are from."
	simplifiedDoc = "Drop networking containers (VPCs, subnets, security groups) " +
		"and show only the services."
	detailDoc = "How much to show: 'full', 'standard' (the same as simplified) or " +
		"'services' (one icon for each type of resource in a network or region, " +
		"with their number; for an overview of a large system)."
	tfNamesDoc       = "Label nodes with full Terraform resource names."
	resourceNamesDoc = "Label nodes with the resource names in the code."
	compatDoc        = "Leave empty for a graph with TerraVision's known mistakes " +
		"corrected. 'terravision' reproduces TerraVision exactly, mistakes included, " +
		"to compare with its diagrams."
	redactDoc = "How much to hide. 'standard' hides what Terraform marks as sensitive " +
		"and what looks like a secret. 'strict' shows no texts from the plan or the " +
		"code but names, sizes, places, address ranges, ports and versions, and " +
		"replaces for_each keys by key-1, key-2: use it when the user wants to share " +
		"the result or says that values are confidential. A server that was started " +
		"in strict mode stays in it."
	correctionsDoc = "Corrections to switch on or off, for example " +
		`["KW-03=on"]. "corrections" in the result says which were on and which ` +
		"made a difference."
	servicesOnlyDoc = "Return just the deduplicated list of cloud service " +
		"types instead of the full graph. Much smaller; use this first " +
		"when you only need to know what a stack is built from."
	statefileDoc = "Optional path to Terraform state (the output of " +
		"`terraform show -json` or `terraform state pull`), to show each " +
		"resource's deployed values in its details panel. Secrets are " +
		"hidden. gocasso never fetches state itself."
	securityDoc = "Optional security scan of the plan, with findings " +
		"marked on the diagram for a reviewer: 'auto' (Checkov if " +
		"installed, else Trivy), 'checkov' or 'trivy'. Leave empty to " +
		"skip. The scanner must be installed on the user's machine."
)

// formatDoc describes the format parameter for the formats of this build.
func formatDoc(formats []string) string {
	return fmt.Sprintf(`File that "path" points to: %s. drawio is editable in draw.io and Lucidchart. `+
		`A PNG, an SVG, a draw.io file and the graph are always saved; use "svg" to embed in Markdown.`,
		strings.Join(formats, ", "))
}

// param is one parameter of a tool.
type param struct {
	name   string
	schema *jsonschema.Schema
}

// object is the schema of a tool's arguments. Parameters keep their order.
func object(required string, params ...param) *jsonschema.Schema {
	s := &jsonschema.Schema{
		Type: "object", Properties: map[string]*jsonschema.Schema{}, Required: []string{required},
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}, // written as false
	}
	for _, p := range params {
		s.Properties[p.name] = p.schema
		s.PropertyOrder = append(s.PropertyOrder, p.name)
	}
	return s
}

func text(name, doc string) param {
	return param{name, &jsonschema.Schema{Type: "string", Description: doc}}
}

func textDefault(name, value, doc string) param {
	p := text(name, doc)
	p.schema.Default, _ = json.Marshal(value) // a string always has JSON
	return p
}

func flag(name string, value bool, doc string) param {
	return param{name, &jsonschema.Schema{Type: "boolean", Description: doc, Default: fmt.Append(nil, value)}}
}

func size(name, doc string) param {
	least := 1.0
	return param{name, &jsonschema.Schema{Type: "integer", Minimum: &least, Description: doc}}
}

func texts(name, doc string) param {
	return param{name, &jsonschema.Schema{Type: "array", Items: &jsonschema.Schema{Type: "string"}, Description: doc}}
}

// mapping is an object with values of one kind; the content is checked by the
// tool, whose messages say what to do.
func mapping(name string, values *jsonschema.Schema, doc string) param {
	return param{name, &jsonschema.Schema{Type: "object", AdditionalProperties: values, Description: doc}}
}

func terraformParams() []param {
	return []param{
		texts("varfile", varfileDoc),
		textDefault("workspace", "default", workspaceDoc),
		textDefault("annotate", "", annotateDoc),
		textDefault("planfile", "", planfileDoc),
		textDefault("graphfile", "", graphfileDoc),
		flag("upgrade", false, upgradeDoc),
		flag("simplified", false, simplifiedDoc),
		flag("mockcreds", false, mockcredsDoc),
		textDefault("compat", "", compatDoc),
		textDefault("redact", "", redactDoc),
		texts("corrections", correctionsDoc),
		textDefault("stack", "", stackDoc),
		textDefault("stack_plans", "", stackPlansDoc),
		textDefault("stack_map", "", stackMapDoc),
		textDefault("group_by", "", groupByDoc),
	}
}

func lookParams(title string) []param {
	return []param{
		size("fontsize", fontsizeDoc),
		size("iconsize", iconsizeDoc),
		text("title", title),
	}
}

func detailParam() param { return textDefault("detail", engine.DefaultDetail, detailDoc) }

func nameParams() []param {
	return []param{flag("use_tf_names", false, tfNamesDoc), flag("use_resource_names", false, resourceNamesDoc)}
}
