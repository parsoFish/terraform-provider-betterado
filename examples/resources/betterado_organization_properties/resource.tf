# Custom properties on the Azure DevOps organization (the collection).
# Only the listed names are managed; other properties are left alone.
resource "betterado_organization_properties" "example" {
  scope = "collection"
  properties = {
    "Contoso.CostCenter" = "1234"
    "Contoso.Owner"      = "platform-team"
  }
}
