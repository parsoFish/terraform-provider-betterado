data "betterado_oauth_whitelist_entries" "all" {}

# Each entry is a JSON object; the service defines its fields.
output "whitelisted_oauth_apps" {
  value = [for entry in data.betterado_oauth_whitelist_entries.all.entries : jsondecode(entry)]
}
