data "betterado_workitemtrackingprocess_rules" "example" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
}

output "system_rule_ids" {
  value = [for rule in data.betterado_workitemtrackingprocess_rules.example.rules : rule.id if rule.customization_type == "system"]
}
