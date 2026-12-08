data "betterado_test_settings_list" "example" {
  project_id = var.project_id
}

output "test_settings_names" {
  value = [for s in data.betterado_test_settings_list.example.test_settings : s.name]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
