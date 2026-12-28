terraform {
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "5.16.0"
    }
  }
}

# Settings of a real login, which must not be used.
provider "azurerm" {
  features {
    key_vault {
      purge_soft_delete_on_destroy = false
    }
  }
  subscription_id = "11111111-1111-1111-1111-111111111111"
  tenant_id       = "11111111-1111-1111-1111-111111111111"
  client_id       = "11111111-1111-1111-1111-111111111111"
  client_secret   = "not-to-be-used"
}

provider "azurerm" {
  alias = "other"
  features {}
}

resource "azurerm_resource_group" "main" {
  name     = "main"
  location = "westeurope"
}

resource "azurerm_virtual_network" "main" {
  provider            = azurerm.other
  name                = "main"
  location            = azurerm_resource_group.main.location
  resource_group_name = azurerm_resource_group.main.name
  address_space       = ["10.0.0.0/16"]
}
