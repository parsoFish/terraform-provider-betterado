data "betterado_project" "example" {
  name = "MyProject"
}

# Every tag in use on a release definition of the project.
data "betterado_release_definition_tags" "project" {
  project_id = data.betterado_project.example.id
}

# The tags of one release definition.
data "betterado_release_definition_tags" "definition" {
  project_id            = data.betterado_project.example.id
  release_definition_id = 42
}

output "project_tags" {
  value = data.betterado_release_definition_tags.project.tags
}

output "definition_tags" {
  value = data.betterado_release_definition_tags.definition.tags
}
