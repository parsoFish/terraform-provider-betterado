data "betterado_extension_authorization" "example" {
  publisher_name  = "ms-devlabs"
  extension_name  = "custom-terraform-tasks"
  registration_id = "00000000-0000-0000-0000-000000000000"
}

output "authorized_scopes" {
  value = data.betterado_extension_authorization.example.scopes
}
