data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_descriptor" "project" {
  storage_key = data.betterado_project.example.id
}

# Search the groups of one project by name prefix (at most 100 results).
data "betterado_graph_subjects" "readers" {
  query            = "Read"
  scope_descriptor = data.betterado_descriptor.project.descriptor
  subject_kind     = ["Group"]
}

output "reader_group_descriptors" {
  value = [for s in data.betterado_graph_subjects.readers.subjects : s.descriptor]
}
