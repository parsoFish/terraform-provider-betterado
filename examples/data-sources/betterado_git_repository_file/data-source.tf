data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_repository_file" "example" {
  repository_id = data.betterado_git_repository.example.id
  file          = "README.md"
  branch        = "refs/heads/main"
}

# Read the same file at the exact commit that was just resolved, for pinning.
data "betterado_git_repository_file" "pinned" {
  repository_id = data.betterado_git_repository.example.id
  file          = "README.md"
  commit_id     = data.betterado_git_repository_file.example.commit_id
}

output "file_content" {
  value = data.betterado_git_repository_file.example.content
}

output "file_author" {
  value = data.betterado_git_repository_file.example.author_name
}
