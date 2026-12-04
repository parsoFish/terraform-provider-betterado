data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_workitem_types" "example" {
  project_id = data.betterado_project.example.id
}

output "work_item_type_names" {
  value = [for type in data.betterado_workitem_types.example.work_item_types : type.name]
}
