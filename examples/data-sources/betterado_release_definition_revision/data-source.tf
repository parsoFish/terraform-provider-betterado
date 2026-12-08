data "betterado_project" "example" {
  name = "MyProject"
}

# Read revision 3 of release definition 42: the raw JSON and a typed view of it.
data "betterado_release_definition_revision" "example" {
  project_id            = data.betterado_project.example.id
  release_definition_id = 42
  revision              = 3
}

output "revision_json" {
  value = data.betterado_release_definition_revision.example.json_content
}

output "revision_stage_names" {
  value = [for s in data.betterado_release_definition_revision.example.stages : s.name]
}
