# The target must already be registered in the deployment group by the
# deployment agent software; the resource adopts it and manages its tags.
# Destroying the resource removes the target's registration.
resource "betterado_deployment_target" "example" {
  project_id          = "00000000-0000-0000-0000-000000000000"
  deployment_group_id = 12
  target_id           = 345
  tags                = ["web", "production"]
}
