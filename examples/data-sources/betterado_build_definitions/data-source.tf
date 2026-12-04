data "betterado_project" "example" {
  name = "MyProject"
}

# Every YAML pipeline in a folder, newest change first.
data "betterado_build_definitions" "yaml" {
  project_id   = data.betterado_project.example.id
  path         = "\\MyFolder"
  process_type = 2
  query_order  = "lastModifiedDescending"
}

output "pipeline_names" {
  value = [for d in data.betterado_build_definitions.yaml.definitions : d.name]
}

# Pipelines whose name starts with "release", with their latest build.
data "betterado_build_definitions" "release" {
  project_id            = data.betterado_project.example.id
  name                  = "release*"
  include_latest_builds = true
}
