data "betterado_project" "example" {
  name = "Example Project"
}

# The query hierarchy: the root folders and one level below them.
data "betterado_workitemqueries" "all" {
  project_id = data.betterado_project.example.id
  depth      = 1
}

# Search the queries by name.
data "betterado_workitemqueries" "open_bugs" {
  project_id  = data.betterado_project.example.id
  name_filter = "Open bugs"
  top         = 10
}

# Read queries by their IDs.
data "betterado_workitemqueries" "selected" {
  project_id = data.betterado_project.example.id
  ids        = [data.betterado_workitemqueries.open_bugs.queries[0].id]
}

output "query_paths" {
  value = [for q in data.betterado_workitemqueries.all.queries : q.path]
}
