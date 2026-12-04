data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_max_file_size" "example" {
  project_id     = data.betterado_project.example.id
  enabled        = true
  blocking       = true
  repository_ids = [data.betterado_git_repository.example.id]
  max_file_size  = 10

  # Optional: size the uncompressed content of a file, not its stored size.
  use_uncompressed_size = false
}
