resource "betterado_workitemtracking_field" "example" {
  name           = "My Custom Field"
  reference_name = "Custom.MyCustomField"
  type           = "string"
  description    = "A custom string field for work items."
  usage          = "workItem"
}

# A field whose create request is sent under a project. The field itself is organization-wide.
resource "betterado_workitemtracking_field" "scoped" {
  name           = "My Scoped Field"
  reference_name = "Custom.MyScopedField"
  type           = "integer"
  project_id     = "00000000-0000-0000-0000-000000000000"
}
