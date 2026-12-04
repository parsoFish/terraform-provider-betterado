# Look up the root area node (with its direct children) for a project.
data "betterado_area" "root" {
  project_id     = "00000000-0000-0000-0000-000000000000"
  fetch_children = true
}

# Look up a specific area path.
data "betterado_area" "sprint" {
  project_id = "00000000-0000-0000-0000-000000000000"
  path       = "/MyArea/SubArea"
}

# Read the whole tree below an area, three levels deep. The children are listed
# depth first, each placed in the tree by its path.
data "betterado_area" "tree" {
  project_id = "00000000-0000-0000-0000-000000000000"
  path       = "/MyArea"
  depth      = 3
}

output "area_node_id" {
  value = data.betterado_area.sprint.node_id
}
