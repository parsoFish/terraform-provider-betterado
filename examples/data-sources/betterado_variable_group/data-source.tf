data "betterado_project" "example" {
  name = "Fabrikam Web"
}

data "betterado_variable_group" "example" {
  project_id = data.betterado_project.example.id
  name       = "fabrikam-shared-settings"
}

output "variable_group_id" {
  value = data.betterado_variable_group.example.id
}
