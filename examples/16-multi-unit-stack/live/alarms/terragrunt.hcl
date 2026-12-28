terraform {
  source = "../../modules/alarms"
}

# Only the order of runs: no output of app is used.
dependencies {
  paths = ["../app"]
}
