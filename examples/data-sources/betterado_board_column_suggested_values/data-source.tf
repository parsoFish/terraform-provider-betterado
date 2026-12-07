data "betterado_project" "example" {
  name = "ExampleProject"
}

# The board column names in use in a project...
data "betterado_board_column_suggested_values" "project" {
  project_id = data.betterado_project.example.id
}

# ...or in the whole organization, when no project is given.
data "betterado_board_column_suggested_values" "organization" {}

output "project_column_names" {
  value = [for v in data.betterado_board_column_suggested_values.project.values : v.name]
}
