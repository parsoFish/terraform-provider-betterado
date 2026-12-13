resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Fabrikam Process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

resource "betterado_workitemtrackingprocess_inherited_page" "example" {
  process_id        = betterado_workitemtrackingprocess_process.example.id
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug" # inherited work item type reference name
  page_id           = "details-page-id"                  # ID of the inherited page to manage
  label             = "Details"
}
