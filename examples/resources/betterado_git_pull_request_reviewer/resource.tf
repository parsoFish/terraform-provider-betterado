data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"

  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_branch" "feature" {
  repository_id = betterado_git_repository.example.id
  name          = "feature/my-change"
  ref_branch    = "master"
}

resource "betterado_git_pull_request" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = betterado_git_repository.example.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = "refs/heads/master"
  title         = "My change"
}

# The creator of the pull request reviews it. Any user or group ID works as reviewer_id.
resource "betterado_git_pull_request_reviewer" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = betterado_git_repository.example.id
  pull_request_id = betterado_git_pull_request.example.pull_request_id
  reviewer_id     = betterado_git_pull_request.example.created_by.id
  is_required     = true
  is_flagged      = true
}
