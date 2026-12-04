data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_branch_policy_min_reviewers" "example" {
  project_id = data.betterado_project.example.id

  settings {
    reviewer_count = 2

    scope {
      repository_id  = data.betterado_git_repository.example.id
      repository_ref = "refs/heads/main"
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_min_reviewers" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_branch_policy_min_reviewers.example.id
}

output "min_reviewers_revision" {
  value = data.betterado_branch_policy_min_reviewers.example.revision
}
