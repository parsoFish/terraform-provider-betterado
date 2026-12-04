resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name       = "example-feed"
  project_id = betterado_project.example.id
}

# The package version is published to the feed by the package tool (npm publish,
# dotnet nuget push, ...), not by Terraform. Once it exists, promote it into the
# built-in "Release" view. A promotion cannot be undone through the API:
# destroying this resource leaves the version in the view.
resource "betterado_feed_package_version_promotion" "example" {
  project_id      = betterado_project.example.id
  feed_id         = betterado_feed.example.id
  protocol        = "npm"
  package_name    = "@example/widget"
  package_version = "1.2.3"
  view            = "Release"
}
