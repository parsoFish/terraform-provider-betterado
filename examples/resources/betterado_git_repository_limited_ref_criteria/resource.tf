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

resource "betterado_git_repository_limited_ref_criteria" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = betterado_git_repository.example.id

  ref_exact_matches = ["refs/heads/main"]
  ref_namespaces    = ["refs/heads/release/", "refs/tags/v/"]
}
