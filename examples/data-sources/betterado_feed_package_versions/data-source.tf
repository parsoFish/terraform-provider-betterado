resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_packages" "example" {
  feed_id            = betterado_feed.example.id
  project_id         = betterado_project.example.id
  protocol_type      = "npm"
  package_name_query = "@example/widget"
}

data "betterado_feed_package_versions" "example" {
  feed_id    = betterado_feed.example.id
  project_id = betterado_project.example.id
  package_id = data.betterado_feed_packages.example.packages[0].id
}

output "versions" {
  value = [for v in data.betterado_feed_package_versions.example.versions : v.version]
}
