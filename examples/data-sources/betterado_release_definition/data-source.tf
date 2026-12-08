data "betterado_project" "example" {
  name = "MyProject"
}

# Look up by ID
data "betterado_release_definition" "by_id" {
  project_id            = data.betterado_project.example.id
  release_definition_id = 42
}

# Look up by name
data "betterado_release_definition" "by_name" {
  project_id = data.betterado_project.example.id
  name       = "My Release Pipeline"
}

# Two folders may hold a definition of the same name: give the folder
data "betterado_release_definition" "by_name_in_folder" {
  project_id = data.betterado_project.example.id
  name       = "My Release Pipeline"
  path       = "\\Team A"
}

output "definition_path" {
  value = data.betterado_release_definition.by_id.path
}

# The whole definition is read back: stages (with approvers and gates), artifacts,
# triggers, variables, tags, comment, revision and the audit attributes.
output "stage_names" {
  value = [for stage in data.betterado_release_definition.by_id.stages : stage.name]
}

output "definition_tags" {
  value = data.betterado_release_definition.by_id.tags
}
