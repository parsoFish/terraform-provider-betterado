data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_task_attachments" "example" {
  project_id     = data.betterado_project.example.id
  release_id     = 42
  environment_id = 8
  attempt_id     = 1
  plan_id        = "00000000-0000-0000-0000-000000000000"
  type           = "summary"
}

output "attachment_names" {
  value = [for attachment in data.betterado_release_task_attachments.example.attachments : attachment.name]
}
