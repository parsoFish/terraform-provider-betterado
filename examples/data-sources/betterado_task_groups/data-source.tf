data "betterado_project" "example" {
  name = "Example Project"
}

# Every task group of the project, newest first.
data "betterado_task_groups" "all" {
  project_id  = data.betterado_project.example.id
  query_order = "createdOnDescending"
}

# Only the task groups with a given name.
data "betterado_task_groups" "deploy" {
  project_id = data.betterado_project.example.id
  names      = ["deploy-steps"]
}
