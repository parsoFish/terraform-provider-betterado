data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_attachments" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 129
  type       = "Distributedtask.Core.Summary"
}

output "attachment_names" {
  value = [for a in data.betterado_build_attachments.example.attachments : a.name]
}
