data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_boards_github_connections" "example" {
  project_id = data.betterado_project.example.id
}

output "github_connection_names" {
  value = data.betterado_boards_github_connections.example.connections[*].name
}
