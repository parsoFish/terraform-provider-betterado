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
  description   = "What this change does."
  labels        = ["automation"]

  # Work items to link, and key/value properties kept on the pull request.
  work_item_ids = [1234]
  properties = {
    "example.ticket" = "OPS-42"
  }

  merge_options = {
    disable_renames = true
  }

  completion_options = {
    merge_strategy       = "squash"
    merge_commit_message = "My change"
  }
}
