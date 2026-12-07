data "betterado_project" "example" {
  name = "Fabrikam"
}

# The approvals a pipeline run is waiting on.
data "betterado_pipeline_approvals" "run" {
  project_id      = data.betterado_project.example.id
  pipeline_run_id = "42"
}

# Every pending approval assigned to a person, with the steps and the caller's permissions.
data "betterado_pipeline_approvals" "pending_for_me" {
  project_id  = data.betterado_project.example.id
  state       = "pending"
  assigned_to = ["approver@example.com"]
  top         = 10
  expand      = "steps,permissions"
}

output "waiting_approval_ids" {
  value = [for a in data.betterado_pipeline_approvals.run.approvals : a.id if a.status == "pending"]
}
