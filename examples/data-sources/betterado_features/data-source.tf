# Every contributed feature definition of the organization.
data "betterado_features" "all" {}

# Only the features that target one contribution.
data "betterado_features" "managed" {
  target_contribution_id = "ms.vss-web.managed-features"
}

# The names of the features that are enabled unless overridden.
output "default_on_features" {
  value = [for f in data.betterado_features.managed.features : f.name if f.default_state]
}
