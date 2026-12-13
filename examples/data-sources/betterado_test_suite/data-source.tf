# Find a suite of a plan by its name.
data "betterado_test_suite" "by_name" {
  project_id = var.project_id
  plan_id    = "42"
  name       = "API Tests"
}

# Or read one by its ID, for example the plan's root suite.
data "betterado_test_suite" "root" {
  project_id = var.project_id
  plan_id    = "42"
  suite_id   = "43"
}

output "suite_children" {
  value = data.betterado_test_suite.root.children
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
