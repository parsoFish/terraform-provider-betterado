data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_project_pipeline_settings" "example" {
  project_id = data.betterado_project.example.id
}

output "fork_protection_enabled" {
  value = data.betterado_project_pipeline_settings.example.fork_protection_enabled
}
