# One web server in each zone. A subnetwork spans the zones of its region.
resource "google_compute_instance" "web" {
  for_each = toset(["b", "c"])

  name         = "web-${each.key}"
  machine_type = "e2-standard-2"
  zone         = "${var.region}-${each.key}"

  boot_disk {
    initialize_params {
      image = "debian-cloud/debian-12"
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.web.id
  }

  metadata = {
    database = google_sql_database_instance.tickets.connection_name
    topic    = google_pubsub_topic.sold.name
  }
}

resource "google_compute_instance_group" "web" {
  for_each = google_compute_instance.web

  name      = "web-${each.key}"
  zone      = each.value.zone
  instances = [each.value.id]

  named_port {
    name = "http"
    port = 8080
  }
}

resource "google_compute_health_check" "web" {
  name = "web"

  http_health_check {
    port = 8080
  }
}

resource "google_compute_backend_service" "web" {
  name                  = "web"
  port_name             = "http"
  protocol              = "HTTP"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  health_checks         = [google_compute_health_check.web.id]

  dynamic "backend" {
    for_each = google_compute_instance_group.web

    content {
      group = backend.value.id
    }
  }
}

resource "google_compute_url_map" "web" {
  name            = "web"
  default_service = google_compute_backend_service.web.id
}

resource "google_compute_target_http_proxy" "web" {
  name    = "web"
  url_map = google_compute_url_map.web.id
}

resource "google_compute_global_forwarding_rule" "web" {
  name                  = "web"
  target                = google_compute_target_http_proxy.web.id
  port_range            = "80"
  load_balancing_scheme = "EXTERNAL_MANAGED"
}
