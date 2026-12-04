data "betterado_workitemtrackingprocess_rule" "example" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
  id                = "00000000-0000-0000-0000-000000000000" # a rule ID, e.g. from the rules data source
}

output "rule_customization_type" {
  value = data.betterado_workitemtrackingprocess_rule.example.customization_type
}
