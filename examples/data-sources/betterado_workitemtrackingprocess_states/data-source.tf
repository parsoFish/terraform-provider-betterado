data "betterado_workitemtrackingprocess_states" "example" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
}

output "state_names" {
  value = [for state in data.betterado_workitemtrackingprocess_states.example.states : state.name]
}
