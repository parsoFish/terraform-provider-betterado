resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_view" "release" {
  feed_id    = betterado_feed.example.id
  project_id = betterado_project.example.id
  name       = "Release"
}

output "release_view_id" {
  value = data.betterado_feed_view.release.id
}
