data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyProject Team"
}

data "betterado_team_members" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "team_admins" {
  value = [for m in data.betterado_team_members.example.members : m.display_name if m.is_team_admin]
}
