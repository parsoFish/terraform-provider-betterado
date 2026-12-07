data "betterado_users_summary" "org" {}

output "licences_left" {
  value = { for l in data.betterado_users_summary.org.licenses : l.license_name => l.available }
}
