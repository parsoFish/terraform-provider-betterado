resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

# Every view of a feed, including the Local, Prerelease and Release views it is created with.
data "betterado_feed_views" "example" {
  feed_id    = "my-artifacts-feed"
  project_id = betterado_project.example.id
}

output "release_view_ids" {
  value = [for v in data.betterado_feed_views.example.views : v.id if v.name == "Release"]
}
