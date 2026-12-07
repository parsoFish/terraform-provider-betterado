data "betterado_test_plans_recycle_bin" "deleted" {
  project_id = var.project_id
}

output "deleted_plan_names" {
  value = [for plan in data.betterado_test_plans_recycle_bin.deleted.plans : plan.name]
}
