data "betterado_feed_packages" "example" {
  feed_id              = betterado_feed.example.id
  project_id           = betterado_project.example.id
  protocol_type        = "npm"
  package_name_query   = "widget"
  include_all_versions = true
}

output "package_names" {
  value = [for p in data.betterado_feed_packages.example.packages : p.name]
}
