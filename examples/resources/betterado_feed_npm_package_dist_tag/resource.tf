resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name       = "my-artifacts-feed"
  project_id = betterado_project.example.id
}

# The package version must already be published to the feed (npm publish).
resource "betterado_feed_npm_package_dist_tag" "example" {
  feed_id      = betterado_feed.example.id
  project_id   = betterado_project.example.id
  package_name = "@my-scope/my-package"
  tag          = "beta"
  version      = "2.0.0-beta.1"
}
