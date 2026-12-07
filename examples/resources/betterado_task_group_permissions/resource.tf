data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_task_group" "example" {
  project_id    = data.betterado_project.example.id
  name          = "example-task-group"
  friendly_name = "Example task group"
  category      = "Build"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  task = [{
    display_name = "Echo"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}

resource "betterado_group" "task_group_editors" {
  scope        = data.betterado_project.example.id
  display_name = "Task group editors"
}

resource "betterado_task_group_permissions" "example" {
  project_id    = data.betterado_project.example.id
  task_group_id = betterado_task_group.example.id
  principal     = betterado_group.task_group_editors.descriptor

  permissions = {
    Administer = "deny"
    Edit       = "allow"
    Delete     = "deny"
  }
}
