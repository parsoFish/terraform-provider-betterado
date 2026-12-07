data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipeline_run_log" "example" {
  project_id  = data.betterado_project.example.id
  pipeline_id = 42
  run_id      = 1001
  log_id      = 1
}

output "log_line_count" {
  value = data.betterado_pipeline_run_log.example.line_count
}
