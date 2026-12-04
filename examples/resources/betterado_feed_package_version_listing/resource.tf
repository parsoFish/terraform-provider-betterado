resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name       = "my-artifacts-feed"
  project_id = betterado_project.example.id
}

# The NuGet package version is pushed by `nuget push`, not by Terraform.
resource "betterado_feed_package_version_listing" "example" {
  feed_id         = betterado_feed.example.id
  project_id      = betterado_project.example.id
  package_name    = "Example.Widget"
  package_version = "1.2.3"
  listed          = false
}
