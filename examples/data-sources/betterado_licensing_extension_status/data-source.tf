data "betterado_licensing_extension_status" "feed" {
  extension_id = "ms.feed"
}

output "users_with_the_extension" {
  value = [for u in data.betterado_licensing_extension_status.feed.users : u.user_id if u.assignment_status == "assigned"]
}
