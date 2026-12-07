data "betterado_project" "example" {
  name = "ExampleProject"
}

# By id.
data "betterado_pipeline" "by_id" {
  project_id  = data.betterado_project.example.id
  pipeline_id = 42
}

# By name; set folder when pipelines in different folders share a name.
data "betterado_pipeline" "by_name" {
  project_id = data.betterado_project.example.id
  name       = "My YAML Pipeline"
  folder     = "\\MyFolder"
}

output "pipeline_yaml_path" {
  value = data.betterado_pipeline.by_name.configuration_path
}

output "pipeline_portal_url" {
  value = data.betterado_pipeline.by_id.web_url
}
