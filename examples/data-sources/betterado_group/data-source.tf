data "betterado_project" "example" {
  name = "MyProject"
}

# Look up a group in a specific project.
data "betterado_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "Contributors"
}

output "contributors_descriptor" {
  value = data.betterado_group.contributors.descriptor
}

# Look a group up by its descriptor, group_id or origin_id instead of its name.
data "betterado_group" "by_descriptor" {
  descriptor = data.betterado_group.contributors.descriptor
}

output "contributors_description" {
  value = data.betterado_group.by_descriptor.description
}
