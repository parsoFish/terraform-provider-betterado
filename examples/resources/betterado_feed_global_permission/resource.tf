data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_group" "feed_creators" {
  scope        = data.betterado_project.example.id
  display_name = "Feed creators"
}

# Members of the group may create feeds in the organisation.
resource "betterado_feed_global_permission" "feed_creators" {
  identity_descriptor = betterado_group.feed_creators.descriptor
  role                = "feedCreator"
}
