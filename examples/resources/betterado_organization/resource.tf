data "betterado_organization" "current" {}

# Adopts the organization the provider is configured for. Nothing is created,
# renamed or moved; destroying the resource only removes it from state.
resource "betterado_organization" "example" {
  name = data.betterado_organization.current.name
}
