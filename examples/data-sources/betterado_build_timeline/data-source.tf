data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_timeline" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

output "failed_tasks" {
  value = [for r in data.betterado_build_timeline.example.records : r.name if r.type == "Task" && r.result == "failed"]
}

# Only the records of one stage, by the stage's reference name.
data "betterado_build_timeline" "stage" {
  project_id = data.betterado_project.example.id
  build_id   = 129
  stage_name = "build"
}
