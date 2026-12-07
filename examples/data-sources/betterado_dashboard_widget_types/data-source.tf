data "betterado_project" "example" {
  name = "Example Project"
}

# The widget catalogue of a team's dashboards in a project.
data "betterado_dashboard_widget_types" "team" {
  scope      = "project_Team"
  project_id = data.betterado_project.example.id
}

# The organisation-wide catalogue of a user's dashboards.
data "betterado_dashboard_widget_types" "user" {
  scope = "collection_User"
}

# Find a widget type by its name.
output "burndown_contribution_id" {
  value = one([
    for w in data.betterado_dashboard_widget_types.team.widget_types : w.contribution_id
    if w.name == "Sprint Burndown"
  ])
}
