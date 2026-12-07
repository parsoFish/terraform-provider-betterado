data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# One backlog level of the team, by the category reference name of its process.
data "betterado_team_backlog" "stories" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  backlog_id = "Microsoft.RequirementCategory"
}

output "stories_default_work_item_type" {
  value = data.betterado_team_backlog.stories.default_work_item_type.name
}
