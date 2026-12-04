data "betterado_organization" "current" {}

# Adopts the account-level organization record of the identity the provider
# authenticates as. Nothing is created, renamed or moved; destroying the
# resource only removes it from state.
resource "betterado_organization" "example" {
  name = data.betterado_organization.current.name
}
