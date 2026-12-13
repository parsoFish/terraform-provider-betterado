data "betterado_project" "example" {
  name = "Fabrikam Web"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Fabrikam Storefront Team"
}

output "team_descriptor" {
  value = data.betterado_team.example.descriptor
}
