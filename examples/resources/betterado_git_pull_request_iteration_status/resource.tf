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

# A check that reports on the first iteration of the pull request. The context (genre and name)
# identifies the status: changing it replaces the status, changing the state updates it.
resource "betterado_git_pull_request_iteration_status" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = betterado_git_repository.example.id
  pull_request_id = betterado_git_pull_request.example.pull_request_id
  iteration_id    = 1
  context_genre   = "continuous-integration"
  context_name    = "ci-build"
  state           = "succeeded"
  description     = "The build passed"
  target_url      = "https://ci.example.com/builds/1"
}
