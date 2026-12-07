resource "betterado_project" "example" {
  name = "example-project"
}

# An area directly under the project's root area.
resource "betterado_area" "team" {
  project_id = betterado_project.example.id
  name       = "Team A"
}

# A child area. Changing name renames it and changing path moves it; the area
# keeps its identity, so work items stay classified under it.
resource "betterado_area" "frontend" {
  project_id = betterado_project.example.id
  path       = betterado_area.team.full_path
  name       = "Frontend"
}

output "frontend_node_id" {
  value = betterado_area.frontend.node_id
}
