resource "betterado_extension" "example" {
  publisher_id = "ms-securitydevops"
  extension_id = "microsoft-security-devops-azdevops"
  disabled     = false

  # Sent to the service when the extension is uninstalled on destroy.
  uninstall_reason      = "no longer needed"
  uninstall_reason_code = "other"
}
