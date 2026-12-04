data "betterado_project" "example" {
  name = "example-project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-project Team"
}

# The work item templates of a team, for one work item type.
data "betterado_workitem_templates" "tasks" {
  project_id          = data.betterado_project.example.id
  team_id             = data.betterado_team.example.id
  work_item_type_name = "Task"
}
