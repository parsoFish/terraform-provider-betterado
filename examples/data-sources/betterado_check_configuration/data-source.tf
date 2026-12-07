data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-environment"
}

resource "betterado_check_branch_control" "example" {
  project_id           = data.betterado_project.example.id
  display_name         = "Only main"
  target_resource_id   = betterado_environment.example.id
  target_resource_type = "environment"
  allowed_branches     = "refs/heads/main"
}

# Read any check configuration, whatever its type, by id.
data "betterado_check_configuration" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_check_branch_control.example.id
}

output "check_type_name" {
  value = data.betterado_check_configuration.example.check_type_name
}
