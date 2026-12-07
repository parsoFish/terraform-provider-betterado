data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# The columns of a team's sprint taskboard. Every state of every work item type
# in the team's task backlog (here Task and Bug) must be mapped to a column.
resource "betterado_taskboard_columns" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id

  columns = [
    {
      name = "To Do"
      mappings = [
        { work_item_type = "Task", state = "New" },
        { work_item_type = "Bug", state = "New" },
      ]
    },
    {
      name = "In Progress"
      mappings = [
        { work_item_type = "Task", state = "Active" },
        { work_item_type = "Bug", state = "Active" },
        { work_item_type = "Bug", state = "Resolved" },
      ]
    },
    {
      name = "Done"
      mappings = [
        { work_item_type = "Task", state = "Closed" },
        { work_item_type = "Bug", state = "Closed" },
      ]
    },
  ]
}
