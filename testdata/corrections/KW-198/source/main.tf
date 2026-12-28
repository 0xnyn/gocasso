# Written by hand from the documentation of the azurerm provider; never applied.
provider "azurerm" {
  features {}
}

resource "azurerm_resource_group" "agents" {
  name = "rg-agents"
  location = "swedencentral"
}

resource "azurerm_user_assigned_identity" "agent" {
  name = "id-agent"
  resource_group_name = azurerm_resource_group.agents.name
  location = azurerm_resource_group.agents.location
}

resource "azurerm_storage_account" "files" {
  name = "stagentfiles"
  resource_group_name = azurerm_resource_group.agents.name
  location = azurerm_resource_group.agents.location
  account_tier = "Standard"
  account_replication_type = "LRS"
}

resource "azurerm_key_vault" "secrets" {
  name = "kv-agents"
  resource_group_name = azurerm_resource_group.agents.name
  location = azurerm_resource_group.agents.location
  tenant_id = "00000000-0000-0000-0000-000000000000"
  sku_name = "standard"
}

resource "azurerm_search_service" "knowledge" {
  name = "srch-agents"
  resource_group_name = azurerm_resource_group.agents.name
  location = azurerm_resource_group.agents.location
  sku = "standard"
}

resource "azurerm_cognitive_account" "foundry" {
  name = "aif-agents"
  resource_group_name = azurerm_resource_group.agents.name
  location = azurerm_resource_group.agents.location
  kind = "AIServices"
  sku_name = "S0"
  project_management_enabled = true
  custom_subdomain_name = "aif-agents"
  identity {
    type = "UserAssigned"
    identity_ids = [azurerm_user_assigned_identity.agent.id]
  }
}

resource "azurerm_cognitive_account_project" "support" {
  name = "support"
  cognitive_account_id = azurerm_cognitive_account.foundry.id
  location = azurerm_resource_group.agents.location
  identity {
    type = "SystemAssigned"
  }
}

resource "azurerm_cognitive_deployment" "chat" {
  name = "gpt-4o"
  cognitive_account_id = azurerm_cognitive_account.foundry.id
  model {
    format = "OpenAI"
    name = "gpt-4o"
    version = "2024-11-20"
  }
  sku {
    name = "GlobalStandard"
    capacity = 10
  }
}

resource "azurerm_cognitive_deployment" "embedding" {
  name = "text-embedding-3-large"
  cognitive_account_id = azurerm_cognitive_account.foundry.id
  model {
    format = "OpenAI"
    name = "text-embedding-3-large"
    version = "1"
  }
  sku {
    name = "Standard"
    capacity = 10
  }
}

resource "azurerm_ai_foundry" "hub" {
  name = "hub-agents"
  resource_group_name = azurerm_resource_group.agents.name
  location = azurerm_resource_group.agents.location
  storage_account_id = azurerm_storage_account.files.id
  key_vault_id = azurerm_key_vault.secrets.id
  identity {
    type = "SystemAssigned"
  }
}

resource "azurerm_ai_foundry_project" "research" {
  name = "research"
  location = azurerm_ai_foundry.hub.location
  ai_services_hub_id = azurerm_ai_foundry.hub.id
  identity {
    type = "SystemAssigned"
  }
}

resource "azurerm_linux_function_app" "api" {
  name = "func-agent"
  resource_group_name = azurerm_resource_group.agents.name
  location = azurerm_resource_group.agents.location
  storage_account_name = azurerm_storage_account.files.name
  site_config {
    application_insights_key = "none"
  }
  connection_string {
    name = "FOUNDRY"
    type = "Custom"
    value = azurerm_cognitive_account.foundry.endpoint
  }
  connection_string {
    name = "SEARCH"
    type = "Custom"
    value = azurerm_search_service.knowledge.name
  }
}
