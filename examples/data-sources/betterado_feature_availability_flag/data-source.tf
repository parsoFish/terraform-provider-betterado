data "betterado_feature_availability_flag" "example" {
  name = "Packaging.Feed.NewArtifactsWeb"
}

# The flag as one user sees it.
data "betterado_feature_availability_flag" "for_user" {
  name       = "Packaging.Feed.NewArtifactsWeb"
  user_email = "someone@example.com"
}

output "effective_state" {
  value = data.betterado_feature_availability_flag.example.effective_state
}
