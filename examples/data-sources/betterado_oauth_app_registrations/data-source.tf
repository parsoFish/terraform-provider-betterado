data "betterado_oauth_app_registrations" "all" {}

output "oauth_app_names" {
  value = [for r in data.betterado_oauth_app_registrations.all.registrations : r.registration_name]
}
