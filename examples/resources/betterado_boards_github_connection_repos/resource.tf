data "betterado_project" "example" {
  name = "my-project"
}

# The connection is made in the portal (project settings, GitHub connections).
data "betterado_boards_github_connections" "example" {
  project_id = data.betterado_project.example.id
}

resource "betterado_boards_github_connection_repos" "example" {
  project_id    = data.betterado_project.example.id
  connection_id = data.betterado_boards_github_connections.example.connections[0].id

  repository_urls = [
    "https://github.com/octocat/hello-world",
  ]
}
