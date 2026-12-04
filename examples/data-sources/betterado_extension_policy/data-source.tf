# The extension permissions of the identity the provider authenticates as.
data "betterado_extension_policy" "me" {}

output "can_install_extensions" {
  value = data.betterado_extension_policy.me.install_permission != "none"
}
