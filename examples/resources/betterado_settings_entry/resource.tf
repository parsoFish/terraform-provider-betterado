# An organisation-wide entry: a JSON value at a slash-separated key.
resource "betterado_settings_entry" "organisation" {
  key   = "Contoso/Reports/Layout"
  value = jsonencode({ columns = 3, showTotals = true })
}

# An entry in a project's scope.
data "betterado_project" "example" {
  name = "Contoso Web"
}

resource "betterado_settings_entry" "project" {
  key         = "Contoso/Reports/Layout"
  value       = jsonencode("compact")
  scope_name  = "project"
  scope_value = data.betterado_project.example.id
}
