data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_workitemquery" "example" {
  project_id = data.betterado_project.example.id
  name       = "Open work"
  area       = "Shared Queries"
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
}

# A chart on the charts tab of the query.
resource "betterado_reporting_chart_configuration" "example" {
  project_id = data.betterado_project.example.id
  scope      = "WorkItemTracking.Queries"
  group_key  = betterado_workitemquery.example.id
  title      = "Work items by state"
  chart_type = "pieChart"

  transform_options = {
    filter   = betterado_workitemquery.example.id
    group_by = "System.State"
    order_by = {
      direction     = "ascending"
      property_name = "System.State"
    }
    measure = {
      aggregation = "count"
    }
  }
}
