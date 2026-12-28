resource "google_sql_database_instance" "tickets" {
  name                = "tickets"
  region              = var.region
  database_version    = "POSTGRES_16"
  deletion_protection = false

  settings {
    tier              = "db-custom-2-7680"
    availability_type = "REGIONAL"
  }
}

resource "google_storage_bucket" "tickets" {
  name                        = "${var.project}-pdf"
  location                    = "EU"
  uniform_bucket_level_access = true
}

resource "google_pubsub_topic" "sold" {
  name = "tickets-sold"
}

resource "google_pubsub_subscription" "render" {
  name  = "render-pdf"
  topic = google_pubsub_topic.sold.id
}

# Renders the PDF of each ticket that was sold.
resource "google_compute_instance" "renderer" {
  name         = "renderer"
  machine_type = "e2-medium"
  zone         = "${var.region}-b"

  boot_disk {
    initialize_params {
      image = "debian-cloud/debian-12"
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.jobs.id
  }

  metadata = {
    subscription = google_pubsub_subscription.render.name
    bucket       = google_storage_bucket.tickets.name
    database     = google_sql_database_instance.tickets.connection_name
  }
}
