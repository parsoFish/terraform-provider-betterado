data "betterado_workitemtrackingprocess_behavior" "example" {
  process_id     = betterado_workitemtrackingprocess_process.example.id
  reference_name = "System.RequirementBacklogBehavior"
}

output "stories_backlog_color" {
  value = data.betterado_workitemtrackingprocess_behavior.example.color
}
