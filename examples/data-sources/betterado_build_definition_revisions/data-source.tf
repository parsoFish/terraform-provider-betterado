data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_definition" "example" {
  project_id = data.betterado_project.example.id
  name       = "My Pipeline"
}

data "betterado_build_definition_revisions" "example" {
  project_id    = data.betterado_project.example.id
  definition_id = data.betterado_build_definition.example.id
}

# The service lists the oldest revision first.
output "last_changed_by" {
  value = data.betterado_build_definition_revisions.example.revisions[length(data.betterado_build_definition_revisions.example.revisions) - 1].changed_by_display_name
}
