package annot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// Node types of agentcore_project.py.
const (
	acRuntime       = "aws_bedrockagentcore_agent_runtime"
	acMemory        = "aws_bedrockagentcore_memory"
	acGateway       = "aws_bedrockagentcore_gateway"
	acTarget        = "aws_bedrockagentcore_gateway_target"
	acAPIKeys       = "aws_bedrockagentcore_api_key_credential_provider"
	acOAuth2        = "aws_bedrockagentcore_oauth2_credential_provider"
	acPolicyEngine  = "aws_bedrockagentcore_policy_engine"
	acEvaluator     = "aws_bedrockagentcore_evaluator"
	acOnlineEval    = "aws_bedrockagentcore_online_evaluation_config"
	acBrowser       = "aws_bedrockagentcore_browser"
	acInterpreter   = "aws_bedrockagentcore_code_interpreter"
	acHarness       = "aws_bedrockagentcore_harness"
	acKnowledgeBase = "aws_bedrockagent_knowledge_base"
	acLambda        = "aws_lambda_function"
	acKMSKey        = "aws_kms_key"
	acUserPool      = "aws_cognito_user_pool"
	// The reference's own nodes, for what no Terraform type describes.
	acBedrockModel = "tv_aws_bedrock_model"
	acConfigBundle = "tv_aws_agentcore_config_bundle"
	acOutside      = "tv_aws_server"
)

var (
	// acModelID is a Bedrock model or inference profile ID, which is safe to
	// show, unlike other values.
	acModelID = regexp.MustCompile(`^(?:(?:us|eu|apac|us-gov|global)\.)?` +
		`(?:anthropic|amazon|meta|mistral|cohere|ai21|deepseek|qwen|openai|writer)` +
		`\.[a-z0-9][a-z0-9.:-]{2,}\n?$`)
	acNotInSlug = regexp.MustCompile(`[^a-z0-9_]`)
)

// InjectAgentcoreProject is inject_agentcore_project, step 6: it adds the
// runtimes, gateways, memories and so on that an AgentCore CLI project file
// (agentcore.json) beside the Terraform source deploys, and links them to the
// plan's resources they name. Links go from what is used to its user, as
// Terraform's do.
//
// Values of environment variables are matched with the plan but never copied,
// as they may be secrets.
//
// The file is found with [FindAgentcoreProject] from State.CodePath and the
// options Agentcore and WorkDir.
//
// A file that cannot be read gives a warning. Its text differs from Python's if
// the JSON is malformed, and NaN and Infinity count as malformed here.
func InjectAgentcoreProject(_ context.Context, st *enrich.State, env enrich.Env) (err error) {
	defer catch(&err)
	const step = "inject_agentcore_project"
	path := FindAgentcoreProject(st.CodePath, env.Options.Agentcore, env.Options.WorkDir)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		env.Warnf(step, "cannot read %s: %s", path, osErrorText(err, path))
		return nil
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		env.Warnf(step, "cannot read %s: %v", path, err)
		return nil
	}
	project, ok := v.(*graph.Dict)
	if !ok {
		return nil
	}
	if st.Graph == nil {
		raise("the state has no graph")
	}
	// Schema paths are relative to the folder that holds agentcore/.
	dir := filepath.Dir(path)
	if filepath.Base(dir) == "agentcore" {
		dir = filepath.Dir(dir)
	}
	in := &injector{
		st: st, dir: dir, names: planNames(st), keys: map[string]string{},
		warn: func(message string) { env.Warnf(step, "%s", message) },
	}
	in.project(project)
	return nil
}

// part is a named entry of the file and its node.
type part struct {
	name graph.Value
	node string
}

// parts are entries by name, in order.
type parts struct{ graph.Map[part] }

// ident is a name as a dict key.
func ident(name graph.Value) string {
	switch name.(type) {
	case *graph.List, *graph.Dict:
		raise("a name must not be %s", short(name))
	}
	return graph.PyRepr(name)
}

func (p *parts) add(name graph.Value, node string) { p.Set(ident(name), part{name, node}) }

func (p *parts) find(name graph.Value) (string, bool) {
	found, ok := p.Lookup(ident(name))
	return found.node, ok
}

type injector struct {
	st    *enrich.State
	dir   string
	names map[string][]string // of the plan's nodes; see planNames
	keys  map[string]string   // KMS keys that are not in the plan, by ARN
	warn  Warn

	memories, credentials, engines, gateways, runtimes, evaluators parts
	runtimeNames                                                   parts
	pools                                                          []string
	// runtimeLinks are from a node to a runtime by name, made at the end.
	runtimeLinks []part
	// laterConnections are the connections of runtimes, with the correction of
	// KW-155.
	laterConnections []func()
}

// entries is "for x in project.get(key) or []", where x must be a dict.
func entries(d *graph.Dict, key string) []*graph.Dict {
	var all []*graph.Dict
	for _, v := range itemsOr(d.Get(key), key) {
		all = append(all, dictOf(v, "an entry of "+key))
	}
	return all
}

// sub is "d.get(key) or {}".
func sub(d *graph.Dict, key string) *graph.Dict { return dictOr(d.Get(key), key) }

func (in *injector) project(p *graph.Dict) {
	for _, memory := range entries(p, "memories") {
		in.memory(memory)
	}
	for _, credential := range entries(p, "credentials") {
		name, kind := credential.Get("name"), acAPIKeys
		if !graph.Truthy(name) {
			continue
		}
		if strings.Contains(pyLower(graph.PyStr(credential.Get("authorizerType"))), "oauth") {
			kind = acOAuth2
		}
		in.credentials.add(name, in.nodeFor(kind, name, dict("type", credential.Get("authorizerType"))))
	}
	for _, engine := range entries(p, "policyEngines") {
		if name := engine.Get("name"); graph.Truthy(name) {
			policies := graph.NewList()
			for _, policy := range entries(engine, "policies") {
				policies.Append(policy.Get("name"))
			}
			node := in.nodeFor(acPolicyEngine, name, dict("policies", policies))
			in.engines.add(name, node)
			in.useKey(node, engine.Get("encryptionKeyArn"), name)
		}
	}
	for _, runtime := range entries(p, "runtimes") {
		if name := runtime.Get("name"); graph.Truthy(name) {
			in.runtimeNames.add(name, "")
		}
	}
	for node := range in.st.Graph.All() {
		if graph.TypeOf(node) == acUserPool {
			in.pools = append(in.pools, node)
		}
	}
	for _, gateway := range entries(p, "agentCoreGateways") {
		in.gateway(gateway)
	}
	for _, target := range entries(p, "unassignedTargets") {
		in.target(target, graph.Str("unassigned"), "")
	}
	for _, runtime := range entries(p, "runtimes") {
		in.runtime(runtime)
	}
	for _, connect := range in.laterConnections {
		connect()
	}
	for _, tool := range entries(p, "mcpRuntimeTools") {
		name := tool.Get("name")
		if !graph.Truthy(name) {
			continue
		}
		node := in.nodeFor(acRuntime, name, dict("protocol", graph.Str("MCP"), "mcp_tool", graph.Bool(true)))
		for _, binding := range entries(tool, "bindings") {
			in.linkRuntimeLater(node, binding.Get("runtimeName"))
		}
	}
	for _, l := range in.runtimeLinks {
		if runtime, ok := in.runtimes.find(l.name); ok {
			in.link(l.node, runtime)
		}
	}
	for _, evaluator := range entries(p, "evaluators") {
		in.evaluator(evaluator)
	}
	for _, config := range entries(p, "onlineEvalConfigs") {
		name := config.Get("name")
		if !graph.Truthy(name) {
			continue
		}
		online := in.nodeFor(acOnlineEval, name, dict("sampling_rate", config.Get("samplingRate")))
		if runtime, ok := in.runtimes.find(config.Get("agent")); ok {
			in.link(runtime, online)
		}
		for _, evaluator := range itemsOr(config.Get("evaluators"), "evaluators") {
			if node, ok := in.evaluators.find(evaluator); ok {
				in.link(node, online)
			}
		}
	}
	for _, base := range entries(p, "knowledgeBases") {
		in.knowledgeBase(base)
	}
	for _, harness := range entries(p, "harnesses") {
		if name := harness.Get("name"); graph.Truthy(name) {
			in.nodeFor(acHarness, name, nil)
		}
	}
	for _, bundle := range entries(p, "configBundles") {
		if name := bundle.Get("name"); graph.Truthy(name) {
			node := in.nodeFor(acConfigBundle, name, dict("components", sortedKeys(sub(bundle, "components"))))
			in.useKey(node, bundle.Get("kmsKeyArn"), name)
		}
	}
}

func sortedKeys(d *graph.Dict) *graph.List {
	keys := d.Keys()
	slices.Sort(keys)
	return graph.NewStrList(keys...)
}

func (in *injector) memory(memory *graph.Dict) {
	name := memory.Get("name")
	if !graph.Truthy(name) {
		return
	}
	strategies := graph.NewList()
	for _, s := range entries(memory, "strategies") {
		strategies.Append(s.Get("type"))
	}
	node := in.nodeFor(acMemory, name, dict(
		"event_expiry_duration", memory.Get("eventExpiryDuration"),
		"strategies", strategies,
	))
	in.memories.add(name, node)
	in.linkAll(in.planNodes(memory.Get("executionRoleArn")), node)
	in.useKey(node, memory.Get("encryptionKeyArn"), name)
}

func (in *injector) gateway(gateway *graph.Dict) {
	name := gateway.Get("name")
	if !graph.Truthy(name) {
		return
	}
	node := in.nodeFor(acGateway, name, dict(
		"protocol_type", gateway.Get("protocolType"),
		"authorizer_type", gateway.Get("authorizerType"),
	))
	in.gateways.add(name, node)
	in.linkAll(in.planNodes(gateway.Get("executionRoleArn")), node)
	in.linkUserPool(gateway, node)
	if engine, ok := in.engines.find(sub(gateway, "policyEngineConfiguration").Get("policyEngineName")); ok {
		in.link(node, engine)
	}
	for _, target := range entries(gateway, "targets") {
		in.target(target, name, node)
	}
}

// target adds a gateway target and what it calls. gateway is "" for one that is
// not assigned yet.
func (in *injector) target(target *graph.Dict, prefix graph.Value, gateway string) {
	name := target.Get("name")
	if !graph.Truthy(name) {
		return
	}
	kind, _ := target.GetStr("targetType")
	arn := sub(target, "lambdaFunctionArn").Get("lambdaArn")
	shownARN := arn
	if _, ok := arn.(graph.Str); !ok {
		shownARN = nil
	}
	tools := graph.NewList()
	for _, tool := range itemsOr(target.Get("toolDefinitions"), "toolDefinitions") {
		if tool, ok := tool.(*graph.Dict); ok {
			tools.Append(tool.Get("name"))
		}
	}
	node := in.nodeFor(acTarget, graph.Str(graph.PyStr(prefix)+"_"+graph.PyStr(name)), dict(
		"target_type", target.Get("targetType"),
		"lambda_arn", shownARN,
		"tools", tools,
	))
	if gateway != "" {
		in.link(gateway, node)
	}
	in.linkAll(in.planNodes(arn), node)
	outside := func(label, host string) {
		in.link(node, in.outside(label+" "+host, dict("host", graph.Str(host))))
	}
	switch kind {
	case "lambda":
		// The CLI builds and deploys this function itself.
		function := acLambda + "." + slug(prefix) + "_" + slug(name)
		in.addNode(function, dict("name", name, "deployed_by", graph.Str("AgentCore CLI")))
		in.link(function, node)
	case "connector":
		// The target is the connector AWS runs, so it has no node of its own.
		label, connector := graph.PyStr(name), target.Get("connectorId")
		if graph.Truthy(connector) {
			label = graph.PyStr(connector)
		}
		ident(connector)
		switch connector {
		case graph.Str("web-search"):
			label = "Web Search"
		case graph.Str("bedrock-knowledge-bases"):
			label = "Knowledge Bases"
		}
		in.label(node, label+" (built-in)")
	case "mcpServer", "passthrough":
		if host := outsideHost(target.Get("endpoint")); host != "" {
			what := "MCP server"
			if protocol := target.Get("protocolType"); graph.Truthy(protocol) && protocol != graph.Value(graph.Str("MCP")) {
				what = graph.PyStr(protocol) + " endpoint"
			}
			outside(what, host)
		}
	case "openApiSchema", "smithyModel":
		if host := in.schemaHost(target.Get("schemaSource")); host != "" {
			outside("API", host)
		}
	case "httpRuntime":
		in.linkRuntimeLater(node, target.Get("runtime"))
	}
	if credential, ok := in.credentials.find(sub(target, "outboundAuth").Get("credentialName")); ok {
		in.link(node, credential)
	}
}

func (in *injector) linkRuntimeLater(node string, runtime graph.Value) {
	if _, ok := in.runtimeNames.find(runtime); ok {
		in.runtimeLinks = append(in.runtimeLinks, part{runtime, node})
	}
}

func (in *injector) runtime(runtime *graph.Dict) {
	name := runtime.Get("name")
	if !graph.Truthy(name) {
		return
	}
	lifecycle := sub(runtime, "lifecycleConfiguration")
	variables := entries(runtime, "envVars")
	variableNames := graph.NewList()
	for _, v := range variables {
		if n := v.Get("name"); graph.Truthy(n) {
			variableNames.Append(n)
		}
	}
	node := in.nodeFor(acRuntime, name, dict(
		"protocol", runtime.Get("protocol"),
		"authorizer_type", runtime.Get("authorizerType"),
		"environment_variables", variableNames,
		"endpoints", sortedKeys(sub(runtime, "endpoints")),
		"model_provider", runtime.Get("modelProvider"),
		"network_mode", runtime.Get("networkMode"),
		"idle_session_timeout", lifecycle.Get("idleRuntimeSessionTimeout"),
		"max_lifetime", lifecycle.Get("maxLifetime"),
	))
	in.runtimes.add(name, node)
	in.linkAll(in.planNodes(runtime.Get("executionRoleArn")), node)

	var model graph.Value
	for _, variable := range variables {
		value, ok := variable.GetStr("value")
		if !ok {
			continue
		}
		// AWS's own identifiers are safe to show; nothing else is.
		switch value {
		case "aws.browser.v1":
			in.link(node, in.builtin(acBrowser, "Browser"))
		case "aws.codeinterpreter.v1":
			in.link(node, in.builtin(acInterpreter, "Code Interpreter"))
		}
		if acModelID.MatchString(value) {
			model = graph.Str(value)
		}
		in.linkAll(in.planNodes(graph.Str(value)), node)
		if strings.Contains(value, "gateway.bedrock-agentcore") {
			named := in.gateways.namedIn(value)
			if len(named) == 0 && in.gateways.Len() == 1 {
				for _, g := range in.gateways.All() {
					named = []string{g.node}
				}
			}
			in.linkAll(named, node)
		}
		in.linkAll(in.memories.namedIn(value), node)
	}
	in.linkUserPool(runtime, node)

	provider := runtime.Get("modelProvider")
	if !graph.Truthy(provider) && model != nil {
		provider = graph.Str("Bedrock")
	}
	if used := in.model(provider, model); used != "" {
		// From the runtime to the model: reverse_relations does not turn the
		// links of the reference's own nodes.
		in.link(node, used)
	}
	for _, v := range itemsOr(runtime.Get("connections"), "connections") {
		to := sub(dictOr(v, "a connection"), "to")
		if in.st.Corrects(enrich.KW155) {
			// Once all runtimes are there.
			known := in.runtimes.Len()
			in.laterConnections = append(in.laterConnections, func() {
				if in.connection(node, to) && in.runtimes.Len() > known {
					in.st.MarkCorrected(enrich.KW155)
				}
			})
			continue
		}
		in.connection(node, to)
	}
}

// connection links a runtime with what it may call, named by ARN or built in.
//
// Upstream quirk (KW-155): another runtime is only found by name if it comes earlier in
// the file.
func (in *injector) connection(runtime string, to *graph.Dict) (toRuntime bool) {
	kind, arn := to.Get("type"), to.Get("arn")
	used := in.planNodes(arn)
	if text, ok := arn.(graph.Str); ok && len(used) == 0 {
		ident(kind)
		tail := string(text[strings.LastIndex(string(text), "/")+1:])
		switch kind {
		case graph.Str("memory"):
			used = in.memories.namedIn(tail)
		case graph.Str("gateway"):
			used = in.gateways.namedIn(tail)
		case graph.Str("runtime"):
			used = in.runtimes.namedIn(tail)
			toRuntime = len(used) > 0
		}
	}
	if len(used) == 0 && !graph.Truthy(arn) {
		switch kind {
		case graph.Str("browser"):
			in.link(runtime, in.builtin(acBrowser, "Browser"))
		case graph.Str("codeInterpreter"):
			in.link(runtime, in.builtin(acInterpreter, "Code Interpreter"))
		}
	}
	in.linkAll(used, runtime)
	return toRuntime
}

func (in *injector) evaluator(evaluator *graph.Dict) {
	name := evaluator.Get("name")
	if !graph.Truthy(name) {
		return
	}
	config := sub(evaluator, "config")
	judge := sub(config, "llmAsAJudge")
	node := in.nodeFor(acEvaluator, name, dict("level", evaluator.Get("level")))
	in.evaluators.add(name, node)
	if judge.Len() > 0 {
		model := judge.Get("model")
		if id, ok := model.(graph.Str); !ok || !acModelID.MatchString(string(id)) {
			model = nil
		}
		provider := judge.Get("modelProvider")
		if !graph.Truthy(provider) {
			provider = graph.Str("Bedrock")
		}
		if used := in.model(provider, model); used != "" {
			in.link(node, used)
		}
	}
	for _, function := range in.planNodes(sub(sub(config, "codeBased"), "external").Get("lambdaArn")) {
		in.link(node, function)
	}
}

func (in *injector) knowledgeBase(base *graph.Dict) {
	name := base.Get("name")
	if !graph.Truthy(name) {
		return
	}
	sources := itemsOr(base.Get("dataSources"), "dataSources")
	types := graph.NewList()
	for _, s := range sources {
		if s, ok := s.(*graph.Dict); ok {
			types.Append(s.Get("type"))
		}
	}
	node := in.nodeFor(acKnowledgeBase, name, dict("data_sources", types))
	for _, s := range sources {
		uri, _ := dictOr(s, "a data source").GetStr("uri")
		if rest, ok := strings.CutPrefix(uri, "s3://"); ok {
			bucket, _, _ := strings.Cut(rest, "/")
			in.linkAll(in.planNodes(graph.Str(bucket)), node)
		}
	}
	if gateway, ok := in.gateways.find(base.Get("gateway")); ok {
		in.link(node, gateway)
	}
}

// slug is _slug.
func slug(name graph.Value) string {
	s := strings.Trim(acNotInSlug.ReplaceAllString(pyLower(graph.PyStr(name)), "_"), "_")
	if s == "" {
		return "unnamed"
	}
	return s
}

// planNames is _plan_names: each name or ARN in the plan, with the nodes that
// carry it. Nodes of a hidden type are left out: a setting never means those.
func planNames(st *enrich.State) map[string][]string {
	meta := st.OriginalMeta
	if meta.Len() == 0 {
		meta = st.Meta
	}
	hidden := st.HiddenTypes()
	index := map[string][]string{}
	for node := range st.Graph.All() {
		if slices.Contains(hidden, graph.TypeOf(node)) {
			continue
		}
		attrs := meta.GetDict(node)
		for _, key := range []string{
			"name", "function_name", "bucket", "table_name", "topic_name", "queue_name",
			"vector_bucket_name", "repository_name", "secret_name", "arn",
		} {
			if value, _ := attrs.GetStr(key); value != "" && value != "True" {
				index[value] = append(index[value], node)
			}
		}
	}
	return index
}

// planNodes returns the plan's nodes that a setting names, by its whole value or
// by the end of an ARN.
//
// Upstream quirk (KW-155): names are not unique across types, so a value that is the name
// of a role and of a table means both.
func (in *injector) planNodes(v graph.Value) []string {
	s, ok := v.(graph.Str)
	value := string(s)
	// Short or numeric settings ("1", "jwt") name nothing.
	if !ok || utf8.RuneCountInString(value) < 3 || pyIsDigit(value) {
		return nil
	}
	candidates := []string{value}
	if strings.HasPrefix(value, "arn:") {
		fields := strings.SplitN(value, ":", 6)
		tail := fields[len(fields)-1]
		candidates = append(candidates, tail, tail[strings.LastIndex(tail, "/")+1:], tail[strings.LastIndex(tail, ":")+1:])
	}
	for _, c := range candidates {
		if nodes, ok := in.names[c]; ok {
			return in.ofService(value, nodes)
		}
	}
	return nil
}

// ofService corrects the second half of KW-155: of several nodes with the name in
// an ARN, those of the service in it are meant, if there are any.
func (in *injector) ofService(value string, nodes []string) []string {
	fields := strings.Split(value, ":")
	if len(nodes) < 2 || len(fields) < 6 || !in.st.Corrects(enrich.KW155) {
		return nodes
	}
	service := "aws_" + strings.ReplaceAll(fields[2], "-", "") + "_"
	own := slices.DeleteFunc(slices.Clone(nodes), func(n string) bool { return !strings.HasPrefix(graph.TypeOf(n), service) })
	if len(own) == 0 || len(own) == len(nodes) {
		return nodes
	}
	in.st.MarkCorrected(enrich.KW155)
	return own
}

// namedIn returns the nodes of the parts whose name is in value as a whole word
// (_names).
func (p *parts) namedIn(value string) []string {
	var nodes []string
	for _, e := range p.All() {
		name := regexp.QuoteMeta(strOf(e.name, "a name"))
		if regexp.MustCompile(`(^|[^A-Za-z0-9])` + name + `([^A-Za-z0-9]|$)`).MatchString(value) {
			nodes = append(nodes, e.node)
		}
	}
	return nodes
}

// link is _link.
func (in *injector) link(from, to string) {
	if from != to {
		in.st.Graph.SetDefault(from, graph.NewNames()).AppendNew(to)
	}
}

// linkAll links each of the nodes to one.
func (in *injector) linkAll(from []string, to string) {
	for _, node := range from {
		in.link(node, to)
	}
}

func (in *injector) linkUserPool(part *graph.Dict, node string) {
	jwt := sub(sub(part, "authorizerConfiguration"), "customJwtAuthorizer")
	if strings.Contains(graph.PyStr(getOr(jwt, "discoveryUrl", graph.Str(""))), "cognito-idp") && len(in.pools) == 1 {
		in.link(in.pools[0], node)
	}
}

// addNode is _add_node: it adds a node unless there is one of the name. Both
// metadata dicts get their own copy, with shared values, as upstream.
func (in *injector) addNode(node string, meta *graph.Dict) bool {
	st := in.st
	if st.Graph.Has(node) {
		return false
	}
	st.Graph.SetLinks(node)
	for _, all := range []**graph.Dict{&st.Meta, &st.OriginalMeta} {
		if *all == nil {
			*all = &graph.Dict{}
		}
		attrs := &graph.Dict{}
		for k, v := range meta.All() {
			attrs.Set(k, v)
		}
		attrs.Set("module", graph.Str("main"))
		attrs.Set("_agentcore_json", graph.Bool(true))
		(*all).Set(node, attrs)
	}
	if st.NodeList != nil {
		st.NodeList.Append(node)
	}
	return true
}

// nodeFor returns the plan's node of a type with a name, or adds one.
func (in *injector) nodeFor(kind string, name graph.Value, meta *graph.Dict) string {
	for node := range in.st.Graph.All() {
		if graph.TypeOf(node) != kind {
			continue
		}
		ident(name)
		attrs := dictOr(in.st.OriginalMeta.Get(node), "metadata of "+node)
		for _, key := range []string{"name", "agent_runtime_name", "evaluator_name"} {
			if n, ok := attrs.Get(key).(graph.Str); ok && graph.PyEqual(n, name) {
				return node
			}
		}
	}
	all := dict("name", name)
	for k, v := range meta.All() {
		all.Set(k, v)
	}
	node := kind + "." + slug(name)
	in.addNode(node, all)
	return node
}

// label is _label: it labels a node through the user's annotations, unless
// those have a label for it.
func (in *injector) label(node, text string) { setLabel(in.st, node, text) }

func setLabel(st *enrich.State, node, text string) {
	if st.Annotations == nil {
		if st.Extras.Has("annotations") { // None
			raise("annotations is not a mapping")
		}
		st.Annotations = &graph.Dict{}
	}
	update := childDict(st.Annotations, "update", "update")
	childDict(update, node, "update of "+node).SetDefault("label", graph.Str(text))
}

// useKey links a node to the KMS key with an ARN: the plan's, or a node for a
// key from elsewhere, one per ARN however many use it.
func (in *injector) useKey(node string, arn, owner graph.Value) {
	text, _ := arn.(graph.Str)
	if !strings.HasPrefix(string(text), "arn:") {
		return
	}
	for _, n := range in.planNodes(arn) {
		if graph.TypeOf(n) == acKMSKey {
			in.link(node, n)
			return
		}
	}
	key, ok := in.keys[string(text)]
	if !ok {
		key = acKMSKey + "." + slug(owner) + "_key"
		in.keys[string(text)] = key
		in.addNode(key, dict("name", graph.Str(graph.PyStr(owner)+" key")))
	}
	in.link(node, key)
}

// outside is _outside: a server outside AWS, one node per label.
func (in *injector) outside(label string, meta *graph.Dict) string {
	node := acOutside + "." + slug(graph.Str(label))
	if in.addNode(node, meta) {
		in.label(node, label)
	}
	return node
}

// model is _model_node: the node for the model of a provider, or "".
func (in *injector) model(provider, model graph.Value) string {
	name, _ := provider.(graph.Str)
	if name == "" {
		return ""
	}
	label := string(name) + " API"
	switch pyLower(string(name)) {
	case "bedrock":
		id, title := graph.Value(graph.Str("bedrock")), "Amazon Bedrock"
		if model != nil {
			id, title = model, title+" "+graph.PyStr(model)
		}
		node := acBedrockModel + "." + slug(id)
		if in.addNode(node, dict("provider", graph.Str("Bedrock"), "model", model)) {
			in.label(node, title)
		}
		return node
	case "anthropic":
		label = "Anthropic API"
	case "openai":
		label = "OpenAI API"
	case "gemini":
		label = "Google Gemini API"
	case "openresponses":
		label = "OpenAI-compatible API"
	}
	return in.outside(label, dict("provider", provider, "model", model))
}

// builtin is _builtin: a tool that AWS runs.
func (in *injector) builtin(kind, name string) string {
	node := kind + ".builtin_" + slug(graph.Str(name))
	if in.addNode(node, dict("name", graph.Str(name), "built_in", graph.Bool(true))) {
		in.label(node, name+" (built-in)")
	}
	return node
}

// OutsideHost is _host: the host of a URL outside AWS, or "". Where Python raises
// a ValueError, for a malformed URL, it returns an error.
func OutsideHost(v graph.Value) (host string, err error) {
	defer catch(&err)
	return outsideHost(v), nil
}

func outsideHost(v graph.Value) string {
	url, _ := v.(graph.Str)
	if !strings.Contains(string(url), "://") {
		return ""
	}
	host := urlHost(string(url))
	if strings.Contains(host, "{") {
		return ""
	}
	for _, aws := range []string{".amazonaws.com", ".on.aws", ".aws.dev", ".api.aws"} {
		if strings.HasSuffix(host, aws) {
			return ""
		}
	}
	return host
}

// schemaHost is _schema_host: the host of the first server that an OpenAPI
// schema in the project folder names, or "".
func (in *injector) schemaHost(source graph.Value) string {
	path, ok := sub(dictOr(source, "schemaSource"), "inline").GetStr("path")
	if !ok {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = in.dir + "/" + path // not Join, which would drop a link before ".."
	}
	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	dir, err := filepath.EvalSymlinks(in.dir)
	if err != nil {
		return ""
	}
	if rel, err := filepath.Rel(dir, file); err != nil || !filepath.IsLocal(rel) { // "..\\" on Windows
		return ""
	}
	data, err := os.ReadFile(file)
	if data = graph.UTF8(data); err != nil || !utf8.Valid(data) {
		return ""
	}
	schema, err := graph.DecodeJSON(data)
	if err != nil {
		if schema, err = DecodeYAML(data); err != nil {
			var y *YAMLError
			if errors.As(err, &y) && y.Unsupported {
				in.warn.say("cannot read %s: %s", file, y.Text(file))
			}
			return ""
		}
	}
	d, _ := schema.(*graph.Dict)
	if servers := d.GetList("servers"); servers != nil && len(servers.Items) > 0 {
		if first, ok := servers.Items[0].(*graph.Dict); ok {
			return outsideHost(first.Get("url"))
		}
	}
	return ""
}

// EnrichAgentcore is enrich_agentcore, the work of the handler
// aws_handle_agentcore_labels in step 10: it labels the gateways and runtimes
// that speak MCP or A2A, and adds the outside MCP servers that gateway targets
// call. pretty must be the reference's pretty_name(node).
func EnrichAgentcore(st *enrich.State, pretty func(node string) string) (err error) {
	defer catch(&err)
	in := &injector{st: st}
	meta := st.OriginalMeta
	if meta.Len() == 0 {
		meta = st.Meta
	}
	for node := range st.Graph.All() {
		attrs, ok := meta.Get(node).(*graph.Dict)
		if !ok && graph.Truthy(meta.Get(node)) {
			continue
		}
		mark := func(text string) {
			in.label(node, strings.ReplaceAll(pretty(node), "\n", " ")+" ("+text+")")
		}
		switch graph.TypeOf(node) {
		case acGateway:
			if strings.ToUpper(graph.PyStr(attrs.Get("protocol_type"))) == "MCP" {
				mark("MCP")
			}
		case acRuntime:
			protocol := attrs.Get("protocol")
			if _, ok := protocol.(graph.Str); !ok {
				protocol = nil
				if configs := attrs.GetList("protocol_configuration"); configs != nil && len(configs.Items) > 0 {
					if first, ok := configs.Items[0].(*graph.Dict); ok {
						protocol = first.Get("server_protocol")
					}
				}
			}
			text := map[string]string{"MCP": "MCP server", "A2A": "A2A", "AGUI": "AG-UI"}[strings.ToUpper(graph.PyStr(protocol))]
			if text != "" && graph.Truthy(attrs.Get("mcp_tool")) {
				text = "MCP tool"
			}
			if text != "" {
				mark(text)
			}
		case acTarget:
			if host := outsideHost(findKey(attrs.Get("target_configuration"), "endpoint")); host != "" {
				in.link(node, in.outside("MCP server "+host, dict("host", graph.Str(host))))
			}
		}
	}
	return nil
}

// findKey is _find_key: the first value under key in nested blocks.
func findKey(v graph.Value, key string) graph.Value {
	var inner []graph.Value
	switch v := v.(type) {
	case *graph.Dict:
		if found, ok := v.Lookup(key); ok {
			return found
		}
		for _, x := range v.All() {
			inner = append(inner, x)
		}
	case *graph.List:
		inner = v.Items
	}
	for _, x := range inner {
		if found := findKey(x, key); found != nil {
			return found
		}
	}
	return nil
}
