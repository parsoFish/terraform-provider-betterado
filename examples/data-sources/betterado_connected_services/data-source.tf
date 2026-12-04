data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_connected_services" "all" {
  project_id = data.betterado_project.example.id
}

# Only the services of one kind.
data "betterado_connected_services" "azure" {
  project_id = data.betterado_project.example.id
  kind       = "azureSubscription"
}

output "connected_service_names" {
  value = [for s in data.betterado_connected_services.all.services : s.name]
}
