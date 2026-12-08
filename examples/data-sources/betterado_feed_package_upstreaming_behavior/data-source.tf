resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_package_upstreaming_behavior" "example" {
  feed_id      = betterado_feed.example.id
  project_id   = betterado_project.example.id
  protocol     = "cargo"
  package_name = "serde"
}

output "serde_versions_from_external_upstreams" {
  value = data.betterado_feed_package_upstreaming_behavior.example.versions_from_external_upstreams
}
