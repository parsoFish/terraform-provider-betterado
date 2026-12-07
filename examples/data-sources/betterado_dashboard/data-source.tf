resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_dashboard" "example" {
  project_id = betterado_project.example.id
  name       = "My Project Dashboard"
}

data "betterado_dashboard" "example" {
  project_id   = betterado_project.example.id
  dashboard_id = betterado_dashboard.example.id
}

output "dashboard_widget_ids" {
  value = data.betterado_dashboard.example.widget_ids
}
