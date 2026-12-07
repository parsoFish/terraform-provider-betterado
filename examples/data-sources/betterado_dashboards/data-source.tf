data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Team"
}

# Every dashboard of one team.
data "betterado_dashboards" "team" {
  project_id = data.betterado_project.example.id
  team_id    = betterado_team.example.id
}

# Every dashboard of the project, project dashboards and teams' dashboards alike.
data "betterado_dashboards" "project" {
  project_id = data.betterado_project.example.id
}

# Look up the team's default dashboard by its name.
output "overview_dashboard_id" {
  value = one([for d in data.betterado_dashboards.team.dashboards : d.id if d.name == "Overview"])
}
