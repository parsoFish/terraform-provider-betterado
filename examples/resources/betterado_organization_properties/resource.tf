# Custom properties on the organization the provider is configured for.
# Only the listed names are managed; other properties are left alone.
resource "betterado_organization_properties" "example" {
  properties = {
    "Contoso.CostCenter" = "1234"
    "Contoso.Owner"      = "platform-team"
  }
}
