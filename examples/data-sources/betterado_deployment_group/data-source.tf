data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_deployment_group" "example" {
  project_id = data.betterado_project.example.id
  name       = "my-deployment-group"
}

# Look a deployment group up by id instead of by name.
data "betterado_deployment_group" "by_id" {
  project_id          = data.betterado_project.example.id
  deployment_group_id = data.betterado_deployment_group.example.deployment_group_id
}

output "deployment_group_tags" {
  value = data.betterado_deployment_group.example.machine_tags
}
