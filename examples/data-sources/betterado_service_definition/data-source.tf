data "betterado_service_definition" "example" {
  service_type = "contoso-reports"
  identifier   = "00000000-0000-0000-0000-000000000000"
}

output "service_definition_display_name" {
  value = data.betterado_service_definition.example.display_name
}
