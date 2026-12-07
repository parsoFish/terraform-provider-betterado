data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

resource "betterado_group" "example" {
  scope        = data.betterado_project.example.id
  display_name = "example-group"
}

# Resolve several descriptors (users, groups, scopes, system subjects) in one call.
data "betterado_graph_subject" "example" {
  descriptors = [
    data.betterado_group.readers.descriptor,
    betterado_group.example.descriptor,
  ]
}

output "reader_group_kind" {
  value = data.betterado_graph_subject.example.subjects[data.betterado_group.readers.descriptor].subject_kind
}

# The identity-descriptor form other resources accept as `identity_descriptor`.
output "reader_group_legacy_descriptor" {
  value = data.betterado_graph_subject.example.subjects[data.betterado_group.readers.descriptor].legacy_descriptor
}
