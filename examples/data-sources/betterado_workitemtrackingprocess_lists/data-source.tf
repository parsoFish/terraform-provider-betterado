data "betterado_workitemtrackingprocess_lists" "example" {
}

output "picklist_names" {
  value = [for list in data.betterado_workitemtrackingprocess_lists.example.lists : list.name]
}
