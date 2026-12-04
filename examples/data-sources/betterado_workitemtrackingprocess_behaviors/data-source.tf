data "betterado_workitemtrackingprocess_behaviors" "example" {
  process_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

output "behavior_names" {
  value = [for behavior in data.betterado_workitemtrackingprocess_behaviors.example.behaviors : behavior.name]
}
