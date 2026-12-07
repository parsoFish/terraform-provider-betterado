data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_group" "maintainers" {
  scope        = data.betterado_project.example.id
  display_name = "Task group maintainers"
}

resource "betterado_task_group" "example" {
  project_id    = data.betterado_project.example.id
  name          = "build-steps"
  friendly_name = "build-steps"
  category      = "Build"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}

# Permissions on one task group. Leave out task_group_id to set them on every
# task group of the project.
resource "betterado_taskgroup_permissions" "example" {
  project_id    = data.betterado_project.example.id
  task_group_id = betterado_task_group.example.id
  principal     = betterado_group.maintainers.descriptor

  permissions = {
    Administer = "allow"
    Edit       = "allow"
    Delete     = "deny"
  }
}
