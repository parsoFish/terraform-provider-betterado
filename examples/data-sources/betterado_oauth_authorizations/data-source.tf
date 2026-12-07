# The delegated OAuth authorizations of the signed-in user.
data "betterado_oauth_authorizations" "me" {}

# The authorizations of another user.
data "betterado_oauth_authorizations" "other" {
  user_id = "00000000-0000-4000-8000-000000000001"
}

output "authorized_scopes" {
  value = [for a in data.betterado_oauth_authorizations.me.authorizations : a.scopes]
}
