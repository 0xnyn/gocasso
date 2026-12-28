package rules

// AgentPlatform says how the agent platform of a provider is drawn: as one
// system, the way the reference draws Amazon Bedrock AgentCore. The reference
// has nothing for Azure and Google Cloud, so this is not part of the generated
// tables, which are compared with it. The correction of KW-198 switches it.
type AgentPlatform struct {
	// Box is the node of the logical group around the system.
	Box string
	// Agents are the types that make it an agent system. Without one of them
	// there is no box.
	Agents []string
	// Members are the types that belong in the box. One of Optional does only if
	// a member links to it, as there can be other uses for it.
	Members  []string
	Optional []string
	// Kinds are the values of the attribute "kind" with which a type belongs to
	// the platform at all; a type that is not here always does.
	Kinds map[string][]string
	// Parts maps a type to those that can own it. Terraform makes a part depend on
	// its owner; what runs is the owner, which uses its parts.
	Parts map[string][]string
	// Models are parts that the owner's other parts of type User use, as the
	// agents of a project use the model deployments of its account.
	Models map[string]User
}

// User is a type that uses the parts of an owner that it shares with them.
type User struct{ Type string }

// Agents returns the agent platform of a provider, or nil. AWS has none here:
// that is in its tables.
func Agents(provider string) *AgentPlatform {
	switch provider {
	case "azure":
		// https://learn.microsoft.com/azure/ai-foundry/concepts/architecture. There
		// are two generations: a hub (azurerm_ai_foundry) with projects, and an
		// account of the kind AIServices with projects.
		return &AgentPlatform{
			Box:    "azurerm_group.ai_foundry",
			Agents: []string{"azurerm_ai_foundry", "azurerm_ai_foundry_project", "azurerm_cognitive_account_project"},
			Members: []string{
				"azurerm_ai_foundry", "azurerm_ai_foundry_project", "azurerm_ai_services", "azurerm_cognitive_account",
				"azurerm_cognitive_account_project", "azurerm_cognitive_deployment",
			},
			Kinds: map[string][]string{"azurerm_cognitive_account": {"AIServices", "OpenAI"}},
			Parts: map[string][]string{
				"azurerm_ai_foundry_project":        {"azurerm_ai_foundry"},
				"azurerm_cognitive_account_project": {"azurerm_cognitive_account"},
				"azurerm_cognitive_deployment":      {"azurerm_cognitive_account", "azurerm_ai_services"},
			},
			Models: map[string]User{"azurerm_cognitive_deployment": {"azurerm_cognitive_account_project"}},
		}
	case "gcp":
		// Vertex AI Agent Engine, Dialogflow CX (Conversational Agents) and the
		// engines of Agent Builder.
		return &AgentPlatform{
			Box: "tv_gcp_logical_group.vertex_ai_agents",
			Agents: []string{
				"google_dialogflow_cx_agent", "google_discovery_engine_assistant", "google_discovery_engine_chat_engine",
				"google_vertex_ai_reasoning_engine",
			},
			Members: []string{
				"google_dialogflow_cx_agent", "google_dialogflow_cx_flow", "google_dialogflow_cx_generator",
				"google_dialogflow_cx_playbook", "google_dialogflow_cx_tool", "google_dialogflow_cx_webhook",
				"google_discovery_engine_assistant", "google_discovery_engine_chat_engine",
				"google_discovery_engine_data_store", "google_discovery_engine_search_engine",
				"google_vertex_ai_reasoning_engine",
			},
			Optional: []string{"google_vertex_ai_endpoint"},
			Parts: map[string][]string{
				"google_dialogflow_cx_flow":      {"google_dialogflow_cx_agent"},
				"google_dialogflow_cx_generator": {"google_dialogflow_cx_agent"},
				"google_dialogflow_cx_playbook":  {"google_dialogflow_cx_agent"},
				"google_dialogflow_cx_tool":      {"google_dialogflow_cx_agent"},
				"google_dialogflow_cx_webhook":   {"google_dialogflow_cx_agent"},
			},
		}
	}
	return nil
}
