resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name       = "example-feed"
  project_id = betterado_project.example.id
}

# The version must already be published to the feed (cargo publish).
# Destroying the resource un-yanks the version.
resource "betterado_feed_cargo_package_version_yank" "example" {
  feed_id         = betterado_feed.example.id
  project_id      = betterado_project.example.id
  package_name    = "my-crate"
  package_version = "1.0.0"
}
