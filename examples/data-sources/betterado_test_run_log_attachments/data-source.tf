data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_test_run_log_attachments" "example" {
  project_id = data.betterado_project.example.id
  run_id     = "42"
}

output "log_files" {
  value = [for a in data.betterado_test_run_log_attachments.example.attachments : a.file_name]
}
