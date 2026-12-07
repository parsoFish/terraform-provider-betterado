data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "Contributors"
}

data "betterado_graph_avatar" "example" {
  subject_descriptor = data.betterado_group.contributors.descriptor
  size               = "large"
}

output "avatar_is_generated" {
  value = data.betterado_graph_avatar.example.is_auto_generated
}
