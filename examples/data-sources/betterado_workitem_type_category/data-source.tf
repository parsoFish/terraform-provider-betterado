data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_workitem_type_category" "example" {
  project_id     = data.betterado_project.example.id
  reference_name = "Microsoft.RequirementCategory"
}

output "requirement_default_type" {
  value = data.betterado_workitem_type_category.example.default_work_item_type
}
