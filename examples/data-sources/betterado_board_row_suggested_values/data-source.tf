data "betterado_project" "example" {
  name = "ExampleProject"
}

# The row (swimlane) names in use in the project. Leave out `project_id` to read the whole organization.
data "betterado_board_row_suggested_values" "example" {
  project_id = data.betterado_project.example.id
}

output "row_names" {
  value = [for v in data.betterado_board_row_suggested_values.example.values : v.name]
}
