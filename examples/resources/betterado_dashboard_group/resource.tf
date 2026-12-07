resource "betterado_project" "example" {
  name = "example-project"
}

resource "betterado_team" "example" {
  project_id = betterado_project.example.id
  name       = "example-team"
}

resource "betterado_dashboard" "overview" {
  project_id = betterado_project.example.id
  team_id    = betterado_team.example.id
  name       = "Overview"
}

resource "betterado_dashboard" "release" {
  project_id = betterado_project.example.id
  team_id    = betterado_team.example.id
  name       = "Release"

  depends_on = [betterado_dashboard.overview]
}

# Put the Release dashboard first. Dashboards of the team that are not listed are left as they are.
resource "betterado_dashboard_group" "example" {
  project_id = betterado_project.example.id
  team_id    = betterado_team.example.id

  dashboard_entries = [
    {
      dashboard_id = betterado_dashboard.release.id
      position     = 1
    },
    {
      dashboard_id = betterado_dashboard.overview.id
      position     = 2
    },
  ]
}
