data "betterado_member_entitlements" "all" {
  select = "projects,extensions"
}

output "members_without_a_login" {
  value = [for m in data.betterado_member_entitlements.all.members : m.member.display_name if m.last_accessed_date == "0001-01-01T00:00:00Z"]
}
