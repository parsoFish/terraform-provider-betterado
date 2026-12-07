data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_manual_intervention" "example" {
  project_id             = data.betterado_project.example.id
  release_id             = 42
  manual_intervention_id = 3
}

output "manual_intervention_status" {
  value = data.betterado_release_manual_intervention.example.status
}
