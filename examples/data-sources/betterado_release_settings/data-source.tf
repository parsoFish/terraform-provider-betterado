data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_release_settings" "example" {
  project_id = data.betterado_project.example.id
}

output "deleted_release_retention_days" {
  value = data.betterado_release_settings.example.retention.days_to_keep_deleted_releases
}
