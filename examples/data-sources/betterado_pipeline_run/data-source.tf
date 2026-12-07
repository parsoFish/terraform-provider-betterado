data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipeline_run" "example" {
  project_id  = data.betterado_project.example.id
  pipeline_id = 42
  run_id      = 1001
}

output "run_state" {
  value = data.betterado_pipeline_run.example.state
}

output "run_result" {
  value = data.betterado_pipeline_run.example.result
}

output "run_pipeline_name" {
  value = data.betterado_pipeline_run.example.pipeline_name
}

output "run_web_url" {
  value = data.betterado_pipeline_run.example.web_url
}

output "run_commit" {
  value = data.betterado_pipeline_run.example.resources_repositories["self"].version
}

output "run_root_yaml_file" {
  value = data.betterado_pipeline_run.example.yaml_details.root_yaml_file.yaml_file
}
