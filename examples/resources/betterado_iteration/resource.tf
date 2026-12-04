resource "betterado_project" "example" {
  name = "example-project"
}

# An iteration directly under the project's root iteration, with dates.
resource "betterado_iteration" "release" {
  project_id = betterado_project.example.id
  name       = "Release 1"
}

# A sprint under it. Changing name renames it and changing path moves it; the
# iteration keeps its identity, so work items stay classified under it.
resource "betterado_iteration" "sprint" {
  project_id  = betterado_project.example.id
  path        = betterado_iteration.release.full_path
  name        = "Sprint 1"
  start_date  = "2026-01-05T00:00:00Z"
  finish_date = "2026-01-16T00:00:00Z"
}

output "sprint_node_id" {
  value = betterado_iteration.sprint.node_id
}
