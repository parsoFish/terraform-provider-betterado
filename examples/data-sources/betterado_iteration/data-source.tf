# Look up the root iteration node (with children) for a project.
data "betterado_iteration" "root" {
  project_id     = "00000000-0000-0000-0000-000000000000"
  fetch_children = true
}

# Look up a specific iteration path, and read its dates.
data "betterado_iteration" "sprint1" {
  project_id = "00000000-0000-0000-0000-000000000000"
  path       = "/Release 1/Sprint 1"
}

output "sprint1_start" {
  value = data.betterado_iteration.sprint1.attributes["startDate"]
}

# Fetch the whole tree: children lists every descendant depth first, each placed
# by its path.
data "betterado_iteration" "tree" {
  project_id = "00000000-0000-0000-0000-000000000000"
  depth      = 3
}
