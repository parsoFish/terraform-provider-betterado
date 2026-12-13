resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

data "betterado_feed" "example" {
  name       = "my-artifacts-feed"
  project_id = betterado_project.example.id
}

output "feed_upstream_locations" {
  value = [for u in data.betterado_feed.example.upstream_source : u.location]
}

# Read the feed through one of its views to fill view, view_id and view_name.
data "betterado_feed" "local_view" {
  name       = "my-artifacts-feed@Local"
  project_id = betterado_project.example.id
}
