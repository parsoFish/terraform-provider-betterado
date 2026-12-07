data "betterado_project" "example" {
  name = "MyProject"
}

# The source branches of the artifacts of release definition 42.
data "betterado_release_definition_source_branches" "example" {
  project_id            = data.betterado_project.example.id
  release_definition_id = 42
}

output "source_branches" {
  value = data.betterado_release_definition_source_branches.example.source_branches
}
