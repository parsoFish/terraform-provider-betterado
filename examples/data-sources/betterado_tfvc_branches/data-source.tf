# Every TFVC branch of a project, with its children.
data "betterado_tfvc_branches" "all" {
  project_id       = "ExampleTfvcProject"
  include_children = true
}

# The branch hierarchies below one server path.
data "betterado_tfvc_branches" "below" {
  scope_path = "$/ExampleTfvcProject"
}

output "branch_paths" {
  value = data.betterado_tfvc_branches.all.branches[*].path
}
