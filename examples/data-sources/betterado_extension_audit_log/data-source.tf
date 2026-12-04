data "betterado_extension_audit_log" "example" {
  publisher_name = "ms-devlabs"
  extension_name = "custom-terraform-tasks"
}

output "audit_actions" {
  value = [for e in data.betterado_extension_audit_log.example.entries : e.audit_action]
}
