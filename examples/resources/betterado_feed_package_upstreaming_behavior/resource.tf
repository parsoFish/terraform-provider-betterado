resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name       = "example-feed"
  project_id = betterado_project.example.id
}

# Offer external versions of this package next to the versions the feed holds.
# Leave a package at "auto" (the default) to keep external versions of a package
# the feed already holds out of reach: the dependency-confusion protection.
resource "betterado_feed_package_upstreaming_behavior" "example" {
  feed_id                          = betterado_feed.example.id
  project_id                       = betterado_project.example.id
  protocol                         = "npm"
  package_name                     = "@example/widget"
  versions_from_external_upstreams = "allowExternalVersions"
}
