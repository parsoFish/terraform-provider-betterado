data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

data "betterado_taskboard_columns" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "taskboard_column_names" {
  value = [for c in data.betterado_taskboard_columns.example.columns : c.name]
}
