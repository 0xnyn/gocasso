resource "google_compute_network" "main" {
  name                    = "ticketing"
  auto_create_subnetworks = false
}

resource "google_compute_subnetwork" "web" {
  name          = "web"
  region        = var.region
  network       = google_compute_network.main.id
  ip_cidr_range = "10.30.1.0/24"
}

resource "google_compute_subnetwork" "jobs" {
  name          = "jobs"
  region        = var.region
  network       = google_compute_network.main.id
  ip_cidr_range = "10.30.2.0/24"
}

resource "google_compute_router" "main" {
  name    = "ticketing"
  region  = var.region
  network = google_compute_network.main.id
}

resource "google_compute_router_nat" "main" {
  name                               = "ticketing"
  region                             = var.region
  router                             = google_compute_router.main.name
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"
}
