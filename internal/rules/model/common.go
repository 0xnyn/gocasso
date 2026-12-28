package model

// Common holds what the reference shares between providers.
type Common struct {
	// RenamedTypes maps an invented node type to its public tv_ name. Order has
	// no effect.
	RenamedTypes []Pair `ref:"renamed_types,dict"`
	// Transformers are the generic operations a handler entry can use.
	Transformers []Transformer `ref:"transformers,dict"`
	// Tables are the tables written inside the reference's code.
	Tables CommonTables `ref:"tables,sorted"`
}

// CommonTables holds the domain tables that the reference keeps in code rather
// than in its config modules. The tags say where: module, function, name; a
// lower-case last part is ours, for a literal without a name.
type CommonTables struct {
	// ProviderPrefixes maps a type prefix to its provider. Order has no effect:
	// no prefix contains another.
	ProviderPrefixes []Pair `ref:"provider_detector.PROVIDER_PREFIXES,dict"`
	// PseudoProviderPrefixes maps the prefix of an invented tv_ type to its
	// provider. Order has no effect.
	PseudoProviderPrefixes []Pair `ref:"provider_detector.TV_PROVIDER_PREFIXES,dict"`
	// SupportedProviders lists the providers that have rules.
	SupportedProviders []string `ref:"provider_detector.SUPPORTED_PROVIDERS"`
	// MessagePrefixes maps a provider to the type prefix used in messages.
	MessagePrefixes []Pair `ref:"tfwrapper._RESOURCE_PREFIX,dict"`
	// NodePrefixes maps a provider to the prefixes of node types it can draw,
	// invented ones included.
	NodePrefixes []ListEntry `ref:"mcp_service._TYPE_PREFIXES,dict"`

	// ExcludedDataSourceTypes is the set of data sources that only look
	// something up and are never drawn.
	ExcludedDataSourceTypes []string `ref:"graphmaker.inject_data_source_nodes.EXCLUDED_DATA_SOURCE_TYPES,set"`
	// SkippedDataSourceEdges is the set of data sources whose use is only an ID
	// lookup, so no link is drawn.
	SkippedDataSourceEdges []string `ref:"graphmaker._create_data_source_edges._SKIP_DS_TYPES,set"`
	// CountAttributes lists the attributes that give a number of copies. Order
	// matters: the first that is set wins.
	CountAttributes []string `ref:"graphmaker._get_instance_count.attributes"`
	// IdentityAttributes lists the attributes that identify a for_each
	// instance. Order matters: most specific first.
	IdentityAttributes []string `ref:"graphmaker._identify_instance.attributes"`
	// ClearedCountAttributes lists the attributes an inserted box does not
	// inherit, so that it is not copied itself. Order has no effect.
	ClearedCountAttributes []string `ref:"resource_transformers.insert_intermediate_node.count_attributes"`

	// OutputSections lists the parts of the parsed source shown in the log.
	OutputSections []string `ref:"helpers.output_sections"`
	// MaxNodes is the number of nodes beyond which a run is refused.
	MaxNodes int `ref:"helpers.DEFAULT_MAX_NODES"`
	// SimplifyTipOver is the number of drawn resources above which --simplified
	// is suggested.
	SimplifyTipOver int `ref:"helpers.SIMPLIFY_TIP_OVER"`
	// DomainSuffixes lists endings that make a text look like a domain name.
	DomainSuffixes []string `ref:"helpers.check_for_domain.exts"`
	// CIDRAttributes maps a network type to the attribute with its address
	// range.
	CIDRAttributes []Pair `ref:"helpers._CIDR_ATTRIBUTES,dict"`
	// BrandCasing maps a lower-case word to a product name's own spelling.
	BrandCasing []Pair `ref:"helpers._BRAND_CASING,dict"`
	// PseudoNodeTitles maps invented types to the title their labels start with.
	PseudoNodeTitles []Pair `ref:"helpers._PSEUDO_NODE_TITLES,dict"`
	// RegionTypes is the set of box types labelled as a region.
	RegionTypes []string `ref:"helpers._REGION_TYPES,set"`
	// UnlabelledKeywords is the set of name fragments that give a blank label.
	UnlabelledKeywords []string `ref:"helpers.pretty_name.skip_keywords,set"`
	// PlaceholderNames is the set of resource names that say nothing, so the
	// module's name may be used instead.
	PlaceholderNames []string `ref:"helpers.pretty_name.placeholders,set"`
	// GenericTypes is the set of types, without provider prefix, for which it is.
	GenericTypes []string `ref:"helpers.pretty_name.generic_types,set"`
	// TierWords maps abbreviations in module names to label words.
	TierWords []Pair `ref:"helpers.pretty_name.tier_words,dict"`
	// CleanupCharacters lists texts replaced with a space when an expression is
	// cleaned. Order matters: each is replaced in turn, and one is two spaces.
	CleanupCharacters []string `ref:"helpers.cleanup.characters"`
	// RemovedFunctions lists Terraform functions reduced to their first
	// argument. Order matters: they are tried in turn.
	RemovedFunctions []string `ref:"helpers.remove_terraform_functions.process_expression.functions"`
	// IntentionallyShared lists type fragments that may be in several boxes
	// without a validation error. Order has no effect.
	IntentionallyShared []string `ref:"helpers.validate_no_shared_connections.INTENTIONAL_SHARED_RESOURCES"`
	// NonDrawable lists types that validation ignores because they are usually
	// not drawn. Order has no effect.
	NonDrawable []string `ref:"helpers.validate_no_shared_connections.NON_DRAWABLE_RESOURCES"`

	// DataReplacements maps a data source reference to the values used for it.
	DataReplacements []ListEntry `ref:"interpreter.DATA_REPLACEMENTS,dict"`
	// HCLFunctionNames is the set of HCL function names that can be mistaken for
	// a module attribute.
	HCLFunctionNames []string `ref:"plan_resolver._HCL_FUNCTION_NAMES,set"`
	// ReferenceAttributes lists the attributes tried when a reference is
	// resolved from the plan. Order matters.
	ReferenceAttributes []string `ref:"plan_resolver._resolve_reference.attributes"`

	// EKSContainerTypes lists the boxes a cluster leaves once its nodes are
	// drawn in them.
	EKSContainerTypes []string `ref:"resource_handlers_aws.handle_eks_cluster_grouping.container_types"`
	// ECSLoadBalancers lists prefixes of the load balancers linked to ECS
	// services.
	ECSLoadBalancers []string `ref:"resource_handlers_aws.link_lb_to_ecs_services.sources"`
	// ECSLoadBalancerVariants lists prefixes of the ones preferred over aws_lb.
	ECSLoadBalancerVariants []string `ref:"resource_handlers_aws.link_lb_to_ecs_services.variant_sources"`
	// SubnetIDAttributes lists the attributes read for lists of subnet IDs.
	// Order matters: IDs are collected in turn.
	SubnetIDAttributes []string `ref:"resource_handlers_aws._collect_subnet_ids_from_meta.attributes"`
	// DatabasePrefixes lists prefixes of nodes that are databases, after
	// consolidation and variants.
	DatabasePrefixes []string `ref:"resource_handlers_aws._DATABASE_PREFIXES"`
	// AuroraPrefixes lists the databases that always span zones.
	AuroraPrefixes []string `ref:"resource_handlers_aws._AURORA_PREFIXES"`
	// PlacementAttributes lists the attributes read to place a resource in its
	// subnet. Order has no effect.
	PlacementAttributes []string `ref:"resource_handlers_aws.place_resources_in_subnets._meta.attributes"`
	// PlacementSkippedPrefixes lists prefixes of nodes that are not placed.
	PlacementSkippedPrefixes []string `ref:"resource_handlers_aws.place_resources_in_subnets.skipped_prefixes"`
	// PlacementLoadBalancers lists the load balancer types copied per subnet.
	PlacementLoadBalancers []string `ref:"resource_handlers_aws.place_resources_in_subnets.lb_types"`

	// ZonalResourceTypes lists the Azure types whose copies get a zone box.
	ZonalResourceTypes []string `ref:"resource_handlers_azure.create_zone_containers.ZONAL_RESOURCE_TYPES"`
	// AzureVMTypes lists the types placed in subnets as virtual machines. Order
	// matters: they are collected in turn, by substring.
	AzureVMTypes []string `ref:"resource_handlers_azure.place_vms_in_subnets.vm_types"`

	// AgentCoreTypes maps the parts of an AgentCore project to node types.
	AgentCoreTypes []Pair `ref:"agentcore_project.TYPES,dict"`
	// AgentCoreIdentityProviders maps a kind of credential to its type.
	AgentCoreIdentityProviders []Pair `ref:"agentcore_project.IDENTITY_PROVIDER_TYPES,dict"`
	// AgentCoreConnectors maps a gateway connector run by AWS to its label.
	AgentCoreConnectors []Pair `ref:"agentcore_project.CONNECTORS,dict"`
	// AgentCoreBuiltinTools maps AWS's identifier of a built-in tool to its node.
	AgentCoreBuiltinTools []BuiltinTool `ref:"agentcore_project.BUILTIN_IDS,dict,tuple"`
	// AgentCoreModelProviders maps a model provider outside AWS to its label.
	AgentCoreModelProviders []Pair `ref:"agentcore_project.PROVIDERS,dict"`
	// AgentCoreAWSHosts lists endings of host names that belong to AWS.
	AgentCoreAWSHosts []string `ref:"agentcore_project._AWS_HOSTS"`
	// AgentCoreProtocolLabels maps a runtime protocol to its label.
	AgentCoreProtocolLabels []Pair `ref:"agentcore_project._PROTOCOL_LABELS,dict"`
	// AgentCoreNameKeys lists the attributes that name a resource, for matching
	// environment variables.
	AgentCoreNameKeys []string `ref:"agentcore_project._NAME_KEYS"`

	// BoxLinkMinimum is Tables.BoxLinkMinimum for a provider without its own.
	BoxLinkMinimum int `ref:"drawing.BOX_LINK_MINIMUM"`
	// BoxLinkSkip is Tables.BoxLinkSkip for a provider without its own.
	BoxLinkSkip []string `ref:"drawing.BOX_LINK_SKIP"`
}

// BuiltinTool is a tool that AWS runs, known by an identifier.
type BuiltinTool struct {
	ID    string `ref:"@key"`
	Type  string `ref:"type"`
	Label string `ref:"label"`
}
