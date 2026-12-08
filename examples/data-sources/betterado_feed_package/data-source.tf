resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

# By name and protocol.
data "betterado_feed_package" "by_name" {
  feed_id       = betterado_feed.example.id
  project_id    = betterado_project.example.id
  package_name  = "my-package"
  protocol_type = "npm"
}

# By package id, with every version.
data "betterado_feed_package" "by_id" {
  feed_id              = betterado_feed.example.id
  project_id           = betterado_project.example.id
  package_id           = data.betterado_feed_package.by_name.package_id
  include_all_versions = true
}
