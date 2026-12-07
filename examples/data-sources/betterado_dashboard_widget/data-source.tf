data "betterado_dashboard_widget" "example" {
  project_id   = "00000000-0000-0000-0000-000000000000"
  dashboard_id = "11111111-1111-1111-1111-111111111111"
  id           = "22222222-2222-2222-2222-222222222222"
}

output "widget_title" {
  value = data.betterado_dashboard_widget.example.name
}
