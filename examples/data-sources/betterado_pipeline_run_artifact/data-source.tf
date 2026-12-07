data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipeline_run_artifact" "example" {
  project_id    = data.betterado_project.example.id
  pipeline_id   = 42
  run_id        = 1001
  artifact_name = "drop"
}

output "artifact_name" {
  value = data.betterado_pipeline_run_artifact.example.name
}
