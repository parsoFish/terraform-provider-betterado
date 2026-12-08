data "betterado_project" "example" {
  name = "ExampleProject"
}

# Annotate a Grafana dashboard when a release deployment completes.
resource "betterado_servicehook_grafana_add_annotation" "example" {
  publisher_id = "rm"
  event_type   = "ms.vss-release.deployment-completed-event"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  url       = "https://grafana.example.com"
  api_token = var.grafana_api_token # kept from this configuration; the service never returns it
  tags      = "release,production"

  annotation_deployment_duration_window = true
}

variable "grafana_api_token" {
  type        = string
  description = "Grafana API token."
  sensitive   = true
}
