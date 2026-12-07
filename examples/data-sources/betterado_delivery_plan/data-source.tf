data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_delivery_plan" "example" {
  project_id = data.betterado_project.example.id
  id         = "00000000-0000-0000-0000-000000000000"
}

output "delivery_plan_name" {
  value = data.betterado_delivery_plan.example.name
}
