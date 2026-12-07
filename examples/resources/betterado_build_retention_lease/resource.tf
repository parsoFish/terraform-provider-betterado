data "betterado_project" "example" {
  name = "ExampleProject"
}

# Keep one pipeline run for 90 days, and keep its pipeline from being deleted meanwhile.
resource "betterado_build_retention_lease" "example" {
  project_id       = data.betterado_project.example.id
  run_id           = 129
  definition_id    = 607
  owner_id         = "Terraform:release-1.0"
  days_valid       = 90
  protect_pipeline = true
}
