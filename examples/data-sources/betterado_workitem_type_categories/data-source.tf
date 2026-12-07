data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_workitem_type_categories" "example" {
  project_id = data.betterado_project.example.id
}

output "category_reference_names" {
  value = [for category in data.betterado_workitem_type_categories.example.categories : category.reference_name]
}
