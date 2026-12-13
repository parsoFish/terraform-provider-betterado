resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

# One Universal Package version, with the dates it was deleted and permanently deleted.
data "betterado_feed_universal_package_version" "example" {
  feed_id         = "my-artifacts-feed"
  project_id      = betterado_project.example.id
  package_name    = "my-tool"
  package_version = "1.2.3"
  show_deleted    = true
}

output "deleted_date" {
  value = data.betterado_feed_universal_package_version.example.deleted_date
}
