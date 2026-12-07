data "betterado_project" "example" {
  name = "MyProject"
}

# The succeeded deployments of release definition 42, oldest first.
data "betterado_release_deployments" "example" {
  project_id            = data.betterado_project.example.id
  release_definition_id = 42
  deployment_status     = "succeeded"
  query_order           = "ascending"
}

output "deployment_ids" {
  value = [for d in data.betterado_release_deployments.example.deployments : d.id]
}
