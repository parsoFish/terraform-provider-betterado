data "betterado_project" "example" {
  name = "ExampleProject"
}

# Only the settings named here are managed; the others keep the service's value.
resource "betterado_project_pipeline_settings" "example" {
  project_id                  = data.betterado_project.example.id
  enforce_job_scope           = true
  enforce_settable_var        = true
  builds_enabled_for_forks    = false
  status_badges_are_private   = true
  publish_pipeline_metadata   = true
  enforce_job_scope_for_forks = true
}
