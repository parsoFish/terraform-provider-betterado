data "betterado_project" "example" {
  name = "MyProject"
}

# Every stage template of the project: the built-in ones and the project's own.
data "betterado_release_definition_environment_templates" "all" {
  project_id = data.betterado_project.example.id
}

output "deletable_templates" {
  value = [for t in data.betterado_release_definition_environment_templates.all.templates : t.name if t.can_delete]
}
