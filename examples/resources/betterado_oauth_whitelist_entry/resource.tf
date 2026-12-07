# The entry is the JSON object the service takes for a whitelist entry. Its fields are not modelled by the provider.
resource "betterado_oauth_whitelist_entry" "example" {
  entry = jsonencode({
    clientId = "00000000-0000-0000-0000-000000000000"
  })
}
