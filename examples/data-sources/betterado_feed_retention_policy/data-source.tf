resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

data "betterado_feed" "example" {
  name       = "my-artifacts-feed"
  project_id = betterado_project.example.id
}

data "betterado_feed_retention_policy" "example" {
  feed_id    = data.betterado_feed.example.id
  project_id = betterado_project.example.id
}

output "retained_versions_per_package" {
  value = data.betterado_feed_retention_policy.example.count_limit
}
