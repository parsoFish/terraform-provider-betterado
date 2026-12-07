data "betterado_project" "example" {
  name = "ExampleProject"
}

# Keep runs for 60 days and artifacts for 30, keep five runs per protected branch.
# Values left out are not managed. Destroying the resource puts back the values the
# project had before.
resource "betterado_build_retention_settings" "example" {
  project_id                       = data.betterado_project.example.id
  purge_runs                       = 60
  purge_artifacts                  = 30
  retain_runs_per_protected_branch = 5
}

# The bounds the organisation's policy allows are read back.
output "purge_runs_bounds" {
  value = [
    betterado_build_retention_settings.example.purge_runs_min,
    betterado_build_retention_settings.example.purge_runs_max,
  ]
}
