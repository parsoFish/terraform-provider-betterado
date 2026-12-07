data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_manual_interventions" "example" {
  project_id = data.betterado_project.example.id
  release_id = 42
}

output "pending_manual_interventions" {
  value = [for mi in data.betterado_release_manual_interventions.example.manual_interventions : mi.name if mi.status == "pending"]
}
