data "betterado_project" "example" {
  name = "ExampleTfvcProject"
}

# The labels named release-*, with the first 50 items of each.
data "betterado_tfvc_labels" "example" {
  project_id      = data.betterado_project.example.id
  name            = "release-*"
  items_per_label = 50
}

output "label_names" {
  value = [for label in data.betterado_tfvc_labels.example.labels : label.name]
}
