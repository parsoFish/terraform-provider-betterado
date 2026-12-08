resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Fabrikam Process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

data "betterado_workitemtrackingprocess_workitemtype" "example" {
  process_id     = betterado_workitemtrackingprocess_process.example.id
  reference_name = "Microsoft.VSTS.WorkItemTypes.Bug"
}

output "workitemtype_name" {
  value = data.betterado_workitemtrackingprocess_workitemtype.example.name
}
