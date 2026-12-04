data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repositories" "example" {
  project_id = data.betterado_project.example.id
}

output "repository_names" {
  value = [for r in data.betterado_git_repositories.example.repositories : r.name]
}

# Ask the service for every clone URL of the repositories (fills valid_remote_urls).
data "betterado_git_repositories" "with_urls" {
  project_id       = data.betterado_project.example.id
  include_all_urls = true
}

output "forks" {
  value = {
    for r in data.betterado_git_repositories.with_urls.repositories : r.name => r.parent_repository_id
    if r.is_fork
  }
}
