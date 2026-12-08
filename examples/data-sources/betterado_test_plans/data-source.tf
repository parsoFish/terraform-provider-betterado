data "betterado_test_plans" "active" {
  project_id          = var.project_id
  filter_active_plans = true
}

output "active_plan_names" {
  value = [for plan in data.betterado_test_plans.active.plans : plan.name]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
