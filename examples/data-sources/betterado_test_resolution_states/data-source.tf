data "betterado_test_resolution_states" "project" {
  project_id = var.project_id
}

output "resolution_state_names" {
  value = [for state in data.betterado_test_resolution_states.project.resolution_states : state.name]
}
