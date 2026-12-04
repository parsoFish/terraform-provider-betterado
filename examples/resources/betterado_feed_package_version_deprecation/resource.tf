resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name       = "my-artifacts-feed"
  project_id = betterado_project.example.id
}

# The npm package version is published by `npm publish`, not by Terraform.
resource "betterado_feed_package_version_deprecation" "example" {
  feed_id           = betterado_feed.example.id
  project_id        = betterado_project.example.id
  package_name      = "@example/widget"
  package_version   = "1.2.3"
  deprecate_message = "Use 2.x: 1.2.3 has a known memory leak."
}
