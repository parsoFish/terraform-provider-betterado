data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_project_settings" "example" {
  project_id = data.betterado_project.example.id
}

output "admin_message" {
  value = data.betterado_project_settings.example.admin_message
}
