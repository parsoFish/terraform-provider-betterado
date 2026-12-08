data "betterado_test_suite_entries" "example" {
  project_id = var.project_id
  suite_id   = "42"
}

output "suite_entry_ids" {
  value = [for e in data.betterado_test_suite_entries.example.entries : e.id]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
