resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name       = "example-feed"
  project_id = betterado_project.example.id
}

# A promotion target: packages added to this view are served to its readers.
resource "betterado_feed_view" "prerelease" {
  feed_id    = betterado_feed.example.id
  project_id = betterado_project.example.id
  name       = "Prerelease"
  visibility = "collection"
}
