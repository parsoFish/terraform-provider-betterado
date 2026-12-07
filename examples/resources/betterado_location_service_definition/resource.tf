# Registers the location of a service of your own. Platform-owned service types
# (git, build, wit, ...) must not be managed here, and writing needs the
# "Write service definitions and/or access mappings" permission.
resource "betterado_location_service_definition" "example" {
  service_type        = "ExampleWidgets"
  display_name        = "Example widgets"
  description         = "The example widget service."
  relative_to_setting = "fullyQualified"
  tool_id             = "ExampleTool"

  location_mappings = [
    {
      access_mapping_moniker = "PublicAccessMapping"
      location               = "https://widgets.example.com/"
    },
  ]

  properties = {
    owner = "platform-team"
  }
}
