data "betterado_project" "example" {
  name = "Fabrikam"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Fabrikam Team"
}

data "betterado_team_field_values" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "default_area_path" {
  value = data.betterado_team_field_values.example.default_value
}
