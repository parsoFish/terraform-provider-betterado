data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_build_retention_settings" "example" {
  project_id = data.betterado_project.example.id
}

output "run_retention_days" {
  value = data.betterado_build_retention_settings.example.purge_runs
}
