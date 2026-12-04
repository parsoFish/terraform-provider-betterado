data "betterado_project" "example" {
  name = "Example Project"
}

# Work items by ID.
data "betterado_workitems" "by_ids" {
  ids    = [1, 2, 3]
  fields = ["System.Title", "System.State"]
}

# Work items matched by a WIQL query.
data "betterado_workitems" "active_bugs" {
  project_id = data.betterado_project.example.id
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project AND [System.WorkItemType] = 'Bug' AND [System.State] = 'Active'"
  top        = 50
  fields     = ["System.Title", "System.AssignedTo"]
}

# Work items returned by a saved query.
data "betterado_workitems" "saved" {
  project_id = data.betterado_project.example.id
  query_id   = "00000000-0000-0000-0000-000000000000"
}

output "active_bug_titles" {
  value = [for wi in data.betterado_workitems.active_bugs.work_items : wi.fields["System.Title"]]
}
