data "betterado_feed_view" "release" {
  feed_id    = betterado_feed.example.id
  project_id = betterado_project.example.id
  name       = "Release"
}

output "release_view_id" {
  value = data.betterado_feed_view.release.id
}
