data "betterado_project" "example" {
  name = "example-project"
}

# Every deleted work item of the project that can still be restored.
data "betterado_workitem_recyclebin" "all" {
  project_id = data.betterado_project.example.id
}

# One deleted work item with the field values it had.
data "betterado_workitem_recyclebin" "one" {
  project_id   = data.betterado_project.example.id
  work_item_id = 42
}
