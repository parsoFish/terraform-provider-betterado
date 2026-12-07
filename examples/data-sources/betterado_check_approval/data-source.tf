data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_environment" "example" {
  name       = "ExampleEnvironment"
  project_id = data.betterado_project.example.id
}

# By the resource the approval is placed on.
data "betterado_check_approval" "by_target" {
  project_id           = data.betterado_project.example.id
  target_resource_type = "environment"
  target_resource_id   = data.betterado_environment.example.id
}

# By its id.
data "betterado_check_approval" "by_id" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "approval_execution_order" {
  value = data.betterado_check_approval.by_target.execution_order
}
