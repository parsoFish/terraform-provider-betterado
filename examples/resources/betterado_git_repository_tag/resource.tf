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

resource "betterado_git_repository_branch" "release" {
  repository_id = betterado_git_repository.example.id
  name          = "release"
  ref_branch    = "refs/heads/main"
}

# A lightweight tag: a ref under refs/tags/.
resource "betterado_git_repository_tag" "lightweight" {
  repository_id    = betterado_git_repository.example.id
  name             = "v1.0.0"
  target_commit_id = betterado_git_repository_branch.release.last_commit_id
}

# An annotated tag with a message and a tagger.
resource "betterado_git_repository_tag" "annotated" {
  repository_id    = betterado_git_repository.example.id
  name             = "v1.0.0-annotated"
  target_commit_id = betterado_git_repository_branch.release.last_commit_id

  annotated_tag = {
    message      = "First release"
    tagger_name  = "Release Bot"
    tagger_email = "release-bot@example.com"
  }
}
