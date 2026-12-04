resource "betterado_extension_install" "example" {
  publisher_id = "ms-securitydevops"
  extension_id = "microsoft-security-devops-azdevops"

  # Optional: set `version` to pin a release, `disabled` to keep the extension
  # installed but switched off,
  # and record why it is uninstalled when the resource is destroyed.
  disabled              = false
  uninstall_reason      = "Replaced by a pipeline task"
  uninstall_reason_code = "other"
}
