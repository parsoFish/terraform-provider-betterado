data "betterado_project" "example" {
  name = "Fabrikam Web"
}

output "default_team_id" {
  value = data.betterado_project.example.default_team_id
}
