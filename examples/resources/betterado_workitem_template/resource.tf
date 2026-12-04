data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "my-project Team"
}

resource "betterado_workitem_template" "example" {
  project_id          = data.betterado_project.example.id
  team_id             = data.betterado_team.example.id
  name                = "Triage task"
  description         = "Defaults for a task that needs triage."
  work_item_type_name = "Task"

  fields = {
    "System.Title" = "Triage: "
    "System.Tags"  = "triage"
  }
}
