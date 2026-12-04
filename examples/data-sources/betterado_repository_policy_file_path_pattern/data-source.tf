data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_file_path_pattern" "example" {
  project_id        = data.betterado_project.example.id
  repository_ids    = [data.betterado_git_repository.example.id]
  filepath_patterns = ["*.exe", "*.dll"]
}

data "betterado_repository_policy_file_path_pattern" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_repository_policy_file_path_pattern.example.id
}

output "filepath_patterns" {
  value = data.betterado_repository_policy_file_path_pattern.example.filepath_patterns
}
