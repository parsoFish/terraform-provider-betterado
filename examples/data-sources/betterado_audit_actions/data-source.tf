data "betterado_audit_actions" "git" {
  area_name = "Git"
}

output "git_removal_actions" {
  value = [for a in data.betterado_audit_actions.git.actions : a.action_id if a.category == "remove"]
}
