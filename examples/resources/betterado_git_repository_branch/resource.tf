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

resource "betterado_git_repository_branch" "example" {
  repository_id = betterado_git_repository.example.id
  name          = "feature/my-branch"
  ref_branch    = "refs/heads/main"
}

# A branch that is locked against pushes. Destroying it unlocks it first.
resource "betterado_git_repository_branch" "locked" {
  repository_id = betterado_git_repository.example.id
  name          = "release/1.0"
  ref_branch    = "refs/heads/main"
  is_locked     = true
}
