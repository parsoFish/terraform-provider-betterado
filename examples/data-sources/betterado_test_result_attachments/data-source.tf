data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_test_result_attachments" "example" {
  project_id = data.betterado_project.example.id
  run_id     = "42"
  result_id  = "100000"
}

output "attachment_names" {
  value = [for a in data.betterado_test_result_attachments.example.attachments : a.file_name]
}
