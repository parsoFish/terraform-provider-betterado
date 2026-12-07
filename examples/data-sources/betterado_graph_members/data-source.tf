data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_descriptor" "project" {
  storage_key = data.betterado_project.example.id
}

# The members of one project scope.
data "betterado_graph_members" "project" {
  scope_descriptor = data.betterado_descriptor.project.descriptor
}

# Only the Microsoft-account members of that scope.
data "betterado_graph_members" "msa" {
  scope_descriptor = data.betterado_descriptor.project.descriptor
  subject_types    = ["msa"]
}

# One member by descriptor.
data "betterado_graph_members" "one" {
  descriptor = tolist(data.betterado_graph_members.project.members)[0].descriptor
}

output "member_display_names" {
  value = [for m in data.betterado_graph_members.project.members : m.display_name]
}
