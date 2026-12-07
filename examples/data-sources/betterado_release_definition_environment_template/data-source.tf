data "betterado_project" "example" {
  name = "ExampleProject"
}

# Look a template up by name (the built-in templates are listed too) ...
data "betterado_release_definition_environment_template" "empty_job" {
  project_id = data.betterado_project.example.id
  name       = "Empty job"
}

# ... or by id.
data "betterado_release_definition_environment_template" "by_id" {
  project_id = data.betterado_project.example.id
  id         = data.betterado_release_definition_environment_template.empty_job.id
}
