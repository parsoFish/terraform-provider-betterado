data "betterado_service_principal_entitlement" "example" {
  id = "00000000-0000-0000-0000-000000000000"
}

output "service_principal_license" {
  value = data.betterado_service_principal_entitlement.example.license_display_name
}
