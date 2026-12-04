data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

data "betterado_group" "example" {
  name       = "[ExampleProject]\\ExampleGroup"
  project_id = data.betterado_project.example.id
}

resource "betterado_branch_policy_auto_reviewers" "example" {
  project_id = data.betterado_project.example.id

  settings {
    auto_reviewer_ids = [data.betterado_group.example.origin_id]

    scope {
      repository_id  = data.betterado_git_repository.example.id
      repository_ref = "refs/heads/main"
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_auto_reviewers" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_branch_policy_auto_reviewers.example.id
}

output "auto_reviewers_revision" {
  value = data.betterado_branch_policy_auto_reviewers.example.revision
}
