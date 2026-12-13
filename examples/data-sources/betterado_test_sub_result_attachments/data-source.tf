data "betterado_test_sub_result_attachments" "example" {
  project_id    = var.project_id
  run_id        = "42"
  result_id     = "100000"
  sub_result_id = "1"
}

output "attachment_file_names" {
  value = [for a in data.betterado_test_sub_result_attachments.example.attachments : a.file_name]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
