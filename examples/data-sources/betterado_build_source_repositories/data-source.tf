data "betterado_project" "example" {
  name = "MyProject"
}

# Repositories visible through a GitHub service connection.
data "betterado_build_source_repositories" "github" {
  project_id          = data.betterado_project.example.id
  provider_name       = "GitHub"
  service_endpoint_id = "00000000-0000-0000-0000-000000000000"
}

# One Azure Repos Git repository, by its ID.
data "betterado_build_source_repositories" "git" {
  project_id    = data.betterado_project.example.id
  provider_name = "TfsGit"
  repository    = "11111111-1111-1111-1111-111111111111"
}

output "github_repository_names" {
  value = [for r in data.betterado_build_source_repositories.github.repositories : r.full_name]
}
