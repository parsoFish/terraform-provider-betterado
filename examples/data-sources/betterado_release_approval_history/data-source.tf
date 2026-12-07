data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release" "example" {
  project_id = data.betterado_project.example.id
  release_id = 42
}

# The approval steps of a stage are listed on the release.
data "betterado_release_approval_history" "example" {
  project_id       = data.betterado_project.example.id
  approval_step_id = data.betterado_release.example.environments[0].pre_deploy_approval_step_ids[0]
}

output "approval_status" {
  value = data.betterado_release_approval_history.example.status
}
