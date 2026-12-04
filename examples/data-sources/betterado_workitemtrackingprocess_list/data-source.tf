resource "betterado_workitemtrackingprocess_list" "example" {
  name  = "Severity levels"
  items = ["Low", "Medium", "High"]
}

data "betterado_workitemtrackingprocess_list" "example" {
  id = betterado_workitemtrackingprocess_list.example.id
}

output "picklist_items" {
  value = data.betterado_workitemtrackingprocess_list.example.items
}
