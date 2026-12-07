data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_case_enforcement" "example" {
  project_id = data.betterado_project.example.id
  enabled    = true
  blocking   = true

  repository_ids          = [data.betterado_git_repository.example.id]
  enforce_consistent_case = true

  # Optional: the other settings of the Git repository settings policy.
  # An attribute that is not set is left unset in the service.
  reject_dot_git                        = true
  strict_vote_mode                      = true
  repo_pull_request_as_draft_by_default = true
}
