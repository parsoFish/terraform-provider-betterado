data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_boards_github_connections" "example" {
  project_id = data.betterado_project.example.id
}

data "betterado_boards_github_connection_repos" "example" {
  project_id    = data.betterado_project.example.id
  connection_id = data.betterado_boards_github_connections.example.connections[0].id
}

output "attached_repositories" {
  value = data.betterado_boards_github_connection_repos.example.repositories[*].url
}
