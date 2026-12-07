# Manage the custom display name and properties of an existing identity. The identity is
# not created or deleted by this resource; destroying it clears what it set. Requires
# the permission to manage identities.
data "betterado_identity_user" "build_service" {
  name          = "Project Collection Build Service (contoso)"
  search_filter = "DisplayName"
}

resource "betterado_identity" "example" {
  identity_id         = data.betterado_identity_user.build_service.id
  custom_display_name = "Contoso Build Service"

  properties = {
    Team = "platform"
  }

  # Send the change through the batch identity update with allowMetaDataUpdate set.
  allow_metadata_update = true
}
