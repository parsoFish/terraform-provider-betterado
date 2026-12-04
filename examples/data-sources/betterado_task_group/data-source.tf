data "betterado_task_group" "example" {
  project_id = var.project_id
  id         = "00000000-0000-0000-0000-000000000000"
}

output "task_group_created_by" {
  value = data.betterado_task_group.example.created_by
}

variable "project_id" {
  type = string
}
