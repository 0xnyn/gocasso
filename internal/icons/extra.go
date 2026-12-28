package icons

// extraIcons are types that the reference has no icon for. They are drawn with
// the closest official icon that is there already. They are not in the generated
// tables, which are the reference's and are compared with it; [For] adds them.
func extraIcons(provider string) map[string]string {
	switch provider {
	case "aws":
		return map[string]string{
			// How a distribution signs its requests to a bucket. AWS has no icon for
			// it; this is that of the distribution.
			"aws_cloudfront_origin_access_control": "networking-content-delivery/cloudfront",
		}
	case "azure":
		return map[string]string{
			// A project of the newer kind of Foundry resource, and that resource
			// itself under its earlier name.
			"azurerm_ai_services":               "ai-machine-learning/ai-foundry",
			"azurerm_cognitive_account_project": "ai-machine-learning/ai-foundry",
			// A deployed model. It is one of the account, whose icon this is.
			"azurerm_cognitive_deployment": "ai-machine-learning/cognitive-services",
		}
	case "gcp":
		return map[string]string{
			"google_dialogflow_cx_generator":      "category/ai-machine-learning",
			"google_dialogflow_cx_playbook":       "category/ai-machine-learning",
			"google_dialogflow_cx_tool":           "category/ai-machine-learning",
			"google_dialogflow_cx_webhook":        "category/ai-machine-learning",
			"google_discovery_engine_assistant":   "category/agents",
			"google_discovery_engine_chat_engine": "category/agents",
		}
	}
	return nil
}

// ExtraTypes returns the types of all providers that have an icon here and none
// in the reference.
func ExtraTypes() []string {
	var types []string
	for _, provider := range []string{"aws", "azure", "gcp"} {
		for t := range extraIcons(provider) {
			types = append(types, t)
		}
	}
	return types
}
