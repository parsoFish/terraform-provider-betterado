# By id.
data "betterado_task_group" "example" {
  project_id = var.project_id
  id         = "00000000-0000-0000-0000-000000000000"
}

# By name, the task group the project holds under that name (drafts are left out).
data "betterado_task_group" "by_name" {
  project_id = var.project_id
  name       = "Build and test"
}

output "task_group_created_by" {
  value = data.betterado_task_group.example.created_by
}

variable "project_id" {
  type = string
}
