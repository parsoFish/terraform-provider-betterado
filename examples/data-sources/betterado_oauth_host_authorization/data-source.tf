# Read the authorization of the organization for an OAuth app registration.
data "betterado_oauth_host_authorization" "example" {
  registration_id = "00000000-0000-0000-0000-000000000001"
}

output "host_authorization_valid" {
  value = data.betterado_oauth_host_authorization.example.is_valid
}
