data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_serviceendpoint_github" "example" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "ExampleGitHubConnection"
}

data "betterado_build_source_webhooks" "example" {
  project_id          = data.betterado_project.example.id
  provider_name       = "github"
  service_endpoint_id = data.betterado_serviceendpoint_github.example.service_endpoint_id
  repository          = "contoso/web"
}

output "webhook_trigger_types" {
  value = [for w in data.betterado_build_source_webhooks.example.webhooks : w.types]
}
