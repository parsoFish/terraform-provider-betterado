resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_permissions" "example" {
  feed_id    = betterado_feed.example.id
  project_id = betterado_project.example.id

  # Only the permissions set on the feed itself, with the identity ids.
  exclude_inherited_permissions = true
  include_ids                   = true
}

output "feed_roles" {
  value = {
    for p in data.betterado_feed_permissions.example.permissions : p.identity_descriptor => p.role
  }
}
