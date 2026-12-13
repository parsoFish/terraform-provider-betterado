resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

# The NuGet packages of a feed that were deleted and can still be restored.
data "betterado_feed_recycle_bin_packages" "example" {
  feed_id              = "my-artifacts-feed"
  project_id           = betterado_project.example.id
  protocol_type        = "NuGet"
  include_all_versions = true
}

output "deleted_package_names" {
  value = [for p in data.betterado_feed_recycle_bin_packages.example.packages : p.name]
}
