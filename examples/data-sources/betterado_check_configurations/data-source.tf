data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-environment"
}

# Every check configured on one resource, whatever its type.
data "betterado_check_configurations" "example" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = betterado_environment.example.id
  target_resource_type = "environment"
}

output "check_ids" {
  value = [for c in data.betterado_check_configurations.example.checks : c.id]
}
