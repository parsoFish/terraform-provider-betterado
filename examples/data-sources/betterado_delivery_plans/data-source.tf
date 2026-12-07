data "betterado_project" "example" {
  name = "Example Project"
}

# The delivery plans of the project. Empty when it has none.
data "betterado_delivery_plans" "example" {
  project_id = data.betterado_project.example.id
}

output "delivery_plan_names" {
  value = [for plan in data.betterado_delivery_plans.example.plans : plan.name]
}
