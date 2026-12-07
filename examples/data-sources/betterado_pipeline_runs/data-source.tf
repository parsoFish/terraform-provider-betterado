data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipeline_runs" "example" {
  project_id  = data.betterado_project.example.id
  pipeline_id = 42
}

output "failed_runs" {
  value = [for r in data.betterado_pipeline_runs.example.runs : r.name if r.result == "failed"]
}
