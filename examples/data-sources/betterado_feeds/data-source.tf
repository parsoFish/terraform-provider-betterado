resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

# The feeds of a project the caller administers; omit project_id for every feed
# of the organisation and feed_role for every feed the caller can see.
data "betterado_feeds" "example" {
  project_id = betterado_project.example.id
  feed_role  = "administrator"
}

output "feed_names" {
  value = [for f in data.betterado_feeds.example.feeds : f.name]
}
