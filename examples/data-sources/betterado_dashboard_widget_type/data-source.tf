data "betterado_dashboard_widget_type" "markdown" {
  contribution_id = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget"
}

# The sizes the widget supports.
output "markdown_widget_sizes" {
  value = [for s in data.betterado_dashboard_widget_type.markdown.allowed_sizes : "${s.column_span}x${s.row_span}"]
}

output "markdown_widget_needs_configuration" {
  value = data.betterado_dashboard_widget_type.markdown.configuration_required
}
