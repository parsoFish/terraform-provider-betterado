data "betterado_user" "owner" {
  principal_name = "owner@example.com"
}

# Every personal access token of the user, with its scope and expiry.
data "betterado_personal_access_tokens" "owner" {
  subject_descriptor = data.betterado_user.owner.descriptor
}

# SSH keys instead of tokens, 100 per request.
data "betterado_personal_access_tokens" "owner_ssh_keys" {
  subject_descriptor = data.betterado_user.owner.descriptor
  is_public_filter   = true
  page_size          = 100
}

output "expiring_tokens" {
  value = [
    for t in data.betterado_personal_access_tokens.owner.tokens : t.display_name
    if t.is_valid && timecmp(t.valid_to, timeadd(timestamp(), "720h")) < 0
  ]
}
