data "betterado_oauth_app_registration" "example" {
  registration_id = "00000000-0000-0000-0000-000000000001"
}

output "oauth_app_scopes" {
  value = data.betterado_oauth_app_registration.example.scopes
}
