data "betterado_feed_nuget_package_version" "example" {
  feed_id         = betterado_feed.example.id
  project_id      = betterado_project.example.id
  package_name    = "My.Package"
  package_version = "1.2.3"
}

output "nuget_listed" {
  value = data.betterado_feed_nuget_package_version.example.listed
}
