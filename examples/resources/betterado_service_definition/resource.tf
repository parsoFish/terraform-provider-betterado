resource "betterado_service_definition" "example" {
  service_type        = "contoso-reports"
  display_name        = "Contoso reports"
  description         = "Where the Contoso reporting service answers."
  relative_path       = "/_apis/reports"
  relative_to_setting = "fullyQualified"
  tool_id             = "contoso"

  location_mappings = [
    {
      access_mapping_moniker = "PublicAccessMapping"
      location               = "https://reports.contoso.example/"
    },
  ]

  properties = {
    owner = "platform-team"
  }
}
