# Every service feature availability flag. Listing needs the
# "View All Feature Flags" permission.
data "betterado_feature_availability_flags" "all" {}

# The flags as one user sees them.
data "betterado_feature_availability_flags" "for_user" {
  user_email = "user@example.com"
}

output "enabled_flags" {
  value = [for f in data.betterado_feature_availability_flags.all.flags : f.name if f.effective_state == "On"]
}
