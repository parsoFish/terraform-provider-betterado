resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Fabrikam Process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

data "betterado_workitemtrackingprocess_layout" "example" {
  process_id        = betterado_workitemtrackingprocess_process.example.id
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
}

# The ids of the pages, sections, groups and controls of the type.
output "page_ids" {
  value = [for page in data.betterado_workitemtrackingprocess_layout.example.pages : page.id]
}
