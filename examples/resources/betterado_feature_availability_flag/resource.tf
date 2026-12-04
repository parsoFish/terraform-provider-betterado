# Sets the explicit state of a service feature flag. Destroying the resource
# sets the explicit state back to Undefined.
resource "betterado_feature_availability_flag" "example" {
  name           = "Packaging.Feed.NewArtifactsWeb"
  explicit_state = "On"
}
