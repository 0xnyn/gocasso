terraform {
  required_version = ">= 1.7"

  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 4.0"
    }
  }
}

provider "azurerm" {
  features {}
}

variable "location" {
  description = "Region of everything"
  type        = string
  default     = "westeurope"
}

variable "ssh_public_key" {
  description = "Public key to sign in with. The private half of this one was thrown away"
  type        = string
  default     = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQDoCNbWvOWA6OAuVs9t6uYz4VMgotLTgGzNt4OfdW4xTEbnIYicPwo3bZrrTIgX7IEk9jzD1cwts4233TBgRg554oPDjqJmgLWAjVH7jcfTnDx6ui9AZ3Jap+GahW+a2k/wN++A5K3yJu5GzXoS58GISiiXKYamJcAMu2r4Nnk5CMk6g6NzO2oxul2mBsmh4ipvUHBUbvqkchngBdZ+4n2tfb4NLusAKq91Qb0sVgE97jl/slxinZyMcCWjKnS54mVfGkZ2cWfi4/eYuiSVxwN6s4xTDc+LltqhUy4s2cG0f8vWCtpg//WdpjihunjnPhuhtp9hVtQFSvC1jZCg8AUJ example"
}

resource "azurerm_resource_group" "main" {
  name     = "rg-bookings"
  location = var.location
}
