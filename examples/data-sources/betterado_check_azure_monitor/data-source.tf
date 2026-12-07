data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_check_azure_monitor" "example" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "alert_severities" {
  value = data.betterado_check_azure_monitor.example.severity
}
