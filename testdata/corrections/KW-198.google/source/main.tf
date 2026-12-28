# Written by hand from the documentation of the google provider; never applied.
provider "google" {
  project = "agents"
  region  = "us-central1"
}

resource "google_service_account" "agent" {
  account_id = "agent"
}

resource "google_storage_bucket" "staging" {
  name = "agent-staging"
  location = "US"
}

resource "google_secret_manager_secret" "api_key" {
  secret_id = "api-key"
  replication {
    auto {
      customer_managed_encryption = []
    }
  }
}

resource "google_vertex_ai_endpoint" "model" {
  name = "model"
  display_name = "model"
  location = "us-central1"
}

resource "google_discovery_engine_data_store" "docs" {
  location = "global"
  data_store_id = "docs"
  display_name = "docs"
  industry_vertical = "GENERIC"
  content_config = "CONTENT_REQUIRED"
}

resource "google_discovery_engine_search_engine" "search" {
  engine_id = "search"
  collection_id = "default_collection"
  location = google_discovery_engine_data_store.docs.location
  display_name = "search"
  data_store_ids = [google_discovery_engine_data_store.docs.data_store_id]
  search_engine_config {
    search_tier = "SEARCH_TIER_STANDARD"
  }
}

resource "google_vertex_ai_reasoning_engine" "support" {
  display_name = "support"
  region = "us-central1"
  spec {
    agent_framework = "google-adk"
    service_account = google_service_account.agent.email
    package_spec {
      pickle_object_gcs_uri = "${google_storage_bucket.staging.url}/agent.pkl"
      python_version = "3.12"
    }
    deployment_spec {
      env {
        name = "MODEL"
        value = google_vertex_ai_endpoint.model.name
      }
      env {
        name = "SEARCH"
        value = google_discovery_engine_search_engine.search.engine_id
      }
      secret_env {
        name = "API_KEY"
        secret_ref {
          secret = google_secret_manager_secret.api_key.secret_id
        }
      }
    }
  }
}

resource "google_dialogflow_cx_agent" "desk" {
  display_name = "desk"
  location = "global"
  default_language_code = "en"
  time_zone = "Europe/Paris"
}

resource "google_dialogflow_cx_tool" "kb" {
  parent = google_dialogflow_cx_agent.desk.id
  display_name = "kb"
  description = "looks in the documents"
  data_store_spec {
    data_store_connections {
      data_store_type = "UNSTRUCTURED"
      data_store = google_discovery_engine_data_store.docs.name
    }
  }
}

resource "google_cloudfunctions2_function" "orders" {
  name = "orders"
  location = "us-central1"
}

resource "google_dialogflow_cx_webhook" "orders" {
  parent = google_dialogflow_cx_agent.desk.id
  display_name = "orders"
  generic_web_service {
    uri = google_cloudfunctions2_function.orders.url
  }
}

resource "google_dialogflow_cx_playbook" "answers" {
  parent = google_dialogflow_cx_agent.desk.id
  display_name = "answers"
  goal = "answer questions"
  referenced_tools = [google_dialogflow_cx_tool.kb.id]
}

resource "google_dialogflow_cx_flow" "main" {
  parent = google_dialogflow_cx_agent.desk.id
  display_name = "main"
}
