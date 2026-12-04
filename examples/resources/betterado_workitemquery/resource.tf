data "betterado_project" "example" {
  name = "my-project"
}

resource "betterado_workitemquery_folder" "team" {
  project_id = data.betterado_project.example.id
  name       = "team"
  area       = "Shared Queries"
}

# Directly under a root area ("Shared Queries" or "My Queries").
resource "betterado_workitemquery" "example" {
  project_id = data.betterado_project.example.id
  name       = "my-query"
  area       = "My Queries"
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
}

# Inside a folder. Changing parent_id (or switching to area) moves the query in
# place. The columns and the sort order come from the SELECT list and the
# ORDER BY clause; they are exported as `columns` and `sort_columns`.
resource "betterado_workitemquery" "open_bugs" {
  project_id = data.betterado_project.example.id
  name       = "open bugs"
  parent_id  = betterado_workitemquery_folder.team.id
  wiql       = <<-EOT
    SELECT [System.Id], [System.Title], [System.State]
    FROM WorkItems
    WHERE [System.TeamProject] = @project AND [System.WorkItemType] = 'Bug'
    ORDER BY [System.Title] DESC
  EOT
}
