resource "betterado_extension" "example" {
  publisher_id = "ms-securitydevops"
  extension_id = "microsoft-security-devops-azdevops"
  disabled     = false

  # Sent to the service when the extension is uninstalled on destroy.
  uninstall_reason      = "no longer needed"
  uninstall_reason_code = "other"
}

# A resource of the removed type betterado_extension_install is carried over, without uninstalling
# the extension, by a moved block (Terraform 1.8 or later); delete the old resource block:
#
# moved {
#   from = betterado_extension_install.example
#   to   = betterado_extension.example
# }
#
# Older Terraform: run `terraform state rm betterado_extension_install.example`, then
# `terraform import betterado_extension.example ms-securitydevops/microsoft-security-devops-azdevops`.
