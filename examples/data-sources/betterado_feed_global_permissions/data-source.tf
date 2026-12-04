data "betterado_feed_global_permissions" "example" {}

output "feed_administrators" {
  value = [for p in data.betterado_feed_global_permissions.example.permissions : p.identity_id if p.role == "administrator"]
}
