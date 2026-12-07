resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_dashboard" "example" {
  project_id = betterado_project.example.id
  name       = "My Project Dashboard"
}

# A Markdown widget, two rows below the top of the dashboard.
resource "betterado_dashboard_widget" "notes" {
  project_id       = betterado_project.example.id
  dashboard_id     = betterado_dashboard.example.id
  name             = "Release notes"
  contribution_id  = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget"
  position_row     = 3
  position_column  = 1
  size_row_span    = 2
  size_column_span = 4
  settings         = jsonencode({ markdown = "# Release notes" })
}
