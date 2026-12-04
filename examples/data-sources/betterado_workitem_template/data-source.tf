data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "my-project Team"
}

data "betterado_workitem_template" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  id         = "22222222-2222-2222-2222-222222222222"
}

output "template_fields" {
  value = data.betterado_workitem_template.example.fields
}
