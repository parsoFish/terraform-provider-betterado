data "betterado_project" "example" {
  name = "MyProject"
}

# The tasks that ran in stage 30 of release 4.
data "betterado_release_environment_tasks" "example" {
  project_id     = data.betterado_project.example.id
  release_id     = 4
  environment_id = 30
}

output "failed_tasks" {
  value = [for t in data.betterado_release_environment_tasks.example.tasks : t.name if t.status == "failed"]
}
