# Adopts the organization the provider's credentials belong to. Destroying the
# resource only removes it from state; it never deletes the organization.
data "betterado_client_config" "org" {}

resource "betterado_collection" "example" {
  name = data.betterado_client_config.org.name
}
