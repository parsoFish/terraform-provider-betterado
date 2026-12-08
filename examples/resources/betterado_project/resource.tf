resource "betterado_project" "example" {
  name               = "Fabrikam Web"
  description        = "The Fabrikam storefront"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}
