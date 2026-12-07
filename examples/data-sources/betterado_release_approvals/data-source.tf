data "betterado_project" "example" {
  name = "MyProject"
}

# Every pre-deployment approval still waiting for an answer.
data "betterado_release_approvals" "pending" {
  project_id    = data.betterado_project.example.id
  status_filter = "pending"
  type_filter   = "preDeploy"
}

output "waiting_stages" {
  value = [for a in data.betterado_release_approvals.pending.approvals : "${a.release_name}/${a.release_environment_name}"]
}
