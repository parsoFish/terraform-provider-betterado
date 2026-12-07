data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_task_group" "example" {
  project_id = data.betterado_project.example.id
  id         = "00000000-0000-0000-0000-000000000000"
}

data "betterado_task_group_revisions" "example" {
  project_id    = data.betterado_project.example.id
  task_group_id = data.betterado_task_group.example.id
}

output "last_change" {
  value = try(
    data.betterado_task_group_revisions.example.revisions[length(data.betterado_task_group_revisions.example.revisions) - 1],
    null,
  )
}
