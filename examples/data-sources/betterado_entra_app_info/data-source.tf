data "betterado_entra_app_info" "info" {}

output "entra_app_info" {
  value = data.betterado_entra_app_info.info.properties
}
