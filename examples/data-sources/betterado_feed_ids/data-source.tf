resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

# Every feed in the organisation.
data "betterado_feed_ids" "organization" {}

# Only the feeds of one project.
data "betterado_feed_ids" "project" {
  project_id = betterado_project.example.id
}

output "feed_ids_by_name" {
  value = { for f in data.betterado_feed_ids.project.feeds : f.name => f.id }
}
