data "betterado_project" "example" {
  name = "my-project"
}

# The project's root nodes (its area root and its iteration root), one level of children.
data "betterado_classification_nodes" "roots" {
  project_id = data.betterado_project.example.id
  depth      = 1
}

# Nodes by integer ID; an unknown ID is skipped instead of failing.
data "betterado_classification_nodes" "by_id" {
  project_id   = data.betterado_project.example.id
  ids          = [data.betterado_classification_nodes.roots.nodes[0].id]
  error_policy = "omit"
}

output "node_paths" {
  value = data.betterado_classification_nodes.roots.nodes[*].path
}
