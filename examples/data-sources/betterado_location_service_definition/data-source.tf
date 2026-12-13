# One entry of the registry. Use betterado_location_service_definitions to list or search it.
data "betterado_location_service_definition" "example" {
  service_type = "ExampleWidgets"
  identifier   = "00000000-0000-0000-0000-000000000000"
}

output "service_definition_display_name" {
  value = data.betterado_location_service_definition.example.display_name
}
