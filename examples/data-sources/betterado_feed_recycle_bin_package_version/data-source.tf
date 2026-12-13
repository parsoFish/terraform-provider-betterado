resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

# Both ids are GUIDs: the package's, and the version's (not the version string).
data "betterado_feed_recycle_bin_package_version" "example" {
  feed_id            = betterado_feed.example.id
  project_id         = betterado_project.example.id
  package_id         = "00000000-0000-0000-0000-000000000000"
  package_version_id = "00000000-0000-0000-0000-000000000001"
}

output "scheduled_permanent_delete_date" {
  value = data.betterado_feed_recycle_bin_package_version.example.scheduled_permanent_delete_date
}
