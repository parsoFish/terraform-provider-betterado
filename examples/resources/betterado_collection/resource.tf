# Adopts the organization the provider's credentials belong to. Destroying the
# resource only removes it from state; it never deletes the organization.
data "betterado_client_config" "org" {}

resource "betterado_collection" "example" {
  name = data.betterado_client_config.org.name

  # Optional: set owner_id to another identity's id to transfer ownership of the
  # organization to it. Left out, the current owner is kept.
  # owner_id = "00000000-0000-0000-0000-000000000000"
}
