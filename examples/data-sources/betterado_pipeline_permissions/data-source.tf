data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipeline_permissions" "example" {
  project_id    = data.betterado_project.example.id
  resource_type = "endpoint"
  resource_id   = "00000000-0000-0000-0000-000000000001"
}

output "authorised_pipelines" {
  value = data.betterado_pipeline_permissions.example.pipeline_ids
}
