data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipeline_run_logs" "example" {
  project_id  = data.betterado_project.example.id
  pipeline_id = 42
  run_id      = 1001
}

output "log_ids" {
  value = [for l in data.betterado_pipeline_run_logs.example.logs : l.id]
}
