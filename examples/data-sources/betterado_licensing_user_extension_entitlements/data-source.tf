data "betterado_user_entitlements" "users" {}

data "betterado_licensing_user_extension_entitlements" "first" {
  user_id = data.betterado_user_entitlements.users.entitlements[0].id
}

output "extensions_of_the_first_user" {
  value = [for e in data.betterado_licensing_user_extension_entitlements.first.extensions : e.extension_gallery_id]
}
