# Look the user up by principal name to get its descriptor.
data "betterado_users" "owner" {
  principal_name = "owner@example.com"
}

locals {
  owner_descriptor = tolist(data.betterado_users.owner.users)[0].descriptor
}

# Every personal access token of the user, with its scope and expiry.
data "betterado_personal_access_tokens" "owner" {
  subject_descriptor = local.owner_descriptor
}

# SSH keys instead of tokens, 100 per request.
data "betterado_personal_access_tokens" "owner_ssh_keys" {
  subject_descriptor = local.owner_descriptor
  is_public_filter   = true
  page_size          = 100
}

output "expiring_tokens" {
  value = [
    for t in data.betterado_personal_access_tokens.owner.tokens : t.display_name
    if t.is_valid && timecmp(t.valid_to, timeadd(timestamp(), "720h")) < 0
  ]
}
