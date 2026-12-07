data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipeline_approval" "example" {
  project_id  = data.betterado_project.example.id
  approval_id = "00000000-0000-0000-0000-000000000000"
}

output "approval_status" {
  value = data.betterado_pipeline_approval.example.status
}

output "approval_run_id" {
  value = data.betterado_pipeline_approval.example.pipeline.run_id
}
