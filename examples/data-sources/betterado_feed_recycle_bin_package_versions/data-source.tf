resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_recycle_bin_package_versions" "example" {
  feed_id    = betterado_feed.example.id
  project_id = betterado_project.example.id
  package_id = "00000000-0000-0000-0000-000000000000"
}

output "recycle_bin_versions" {
  value = [for v in data.betterado_feed_recycle_bin_package_versions.example.versions : v.version]
}
