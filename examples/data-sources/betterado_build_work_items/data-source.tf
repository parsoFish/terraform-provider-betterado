data "betterado_project" "example" {
  name = "MyProject"
}

# The work items linked to a run.
data "betterado_build_work_items" "run" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

# The work items between two runs of the same pipeline.
data "betterado_build_work_items" "range" {
  project_id    = data.betterado_project.example.id
  from_build_id = 120
  to_build_id   = 129
}

output "linked_work_item_ids" {
  value = [for w in data.betterado_build_work_items.run.work_items : w.id]
}
