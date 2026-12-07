data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_dashboard" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Dashboard"
}

# The widgets placed on a dashboard. Add team_id for a dashboard of a team.
data "betterado_dashboard_widgets" "example" {
  project_id   = data.betterado_project.example.id
  dashboard_id = betterado_dashboard.example.id
}

# The version token of the widget list, null while the dashboard holds no widget.
output "widgets_etag" {
  value = data.betterado_dashboard_widgets.example.etag
}

output "widget_names" {
  value = [for w in data.betterado_dashboard_widgets.example.widgets : w.name]
}
