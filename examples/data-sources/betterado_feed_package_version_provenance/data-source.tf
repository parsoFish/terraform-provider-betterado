resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_packages" "example" {
  feed_id       = betterado_feed.example.id
  project_id    = betterado_project.example.id
  protocol_type = "npm"
}

data "betterado_feed_package_version" "example" {
  feed_id    = betterado_feed.example.id
  project_id = betterado_project.example.id
  package_id = data.betterado_feed_packages.example.packages[0].id
  version    = "1.2.3"
}

data "betterado_feed_package_version_provenance" "example" {
  feed_id            = betterado_feed.example.id
  project_id         = betterado_project.example.id
  package_id         = data.betterado_feed_packages.example.packages[0].id
  package_version_id = data.betterado_feed_package_version.example.package_version_id
}

output "published_by" {
  value = data.betterado_feed_package_version_provenance.example.publisher_user_identity_id
}
