resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

# The feeds in a project's recycle bin; omit project_id for the organisation's.
data "betterado_deleted_feeds" "example" {
  project_id = betterado_project.example.id
}

output "deleted_feed_names" {
  value = [for f in data.betterado_deleted_feeds.example.feeds : f.name]
}
