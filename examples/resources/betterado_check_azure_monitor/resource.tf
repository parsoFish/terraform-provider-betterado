data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_environment" "example" {
  name       = "ExampleEnvironment"
  project_id = data.betterado_project.example.id
}

resource "betterado_check_azure_monitor" "example" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = data.betterado_environment.example.id
  target_resource_type = "environment"
  display_name         = "No active alerts"

  azure_service_connection_id = "00000000-0000-0000-0000-000000000001"
  resource_group_name         = "rg-example"

  filter_type       = "alertrule"
  filter_alert_rule = "cpu-high"

  severity          = ["Sev0", "Sev1"]
  time_range        = "1d"
  alert_state       = ["New", "Acknowledged"]
  monitor_condition = ["Fired"]
}
