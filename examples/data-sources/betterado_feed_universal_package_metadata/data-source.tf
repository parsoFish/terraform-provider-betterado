resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

# The manifest and super-root ids and the size of one Universal Package version.
data "betterado_feed_universal_package_metadata" "example" {
  feed_id         = "my-artifacts-feed"
  project_id      = betterado_project.example.id
  package_name    = "my-tool"
  package_version = "1.2.3"
}

output "package_size_bytes" {
  value = data.betterado_feed_universal_package_metadata.example.package_size
}
