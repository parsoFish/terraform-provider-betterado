data "betterado_project" "example" {
  name = "MyProject"
}

# The artifact types a release definition can use, with the inputs each takes.
data "betterado_release_artifact_types" "all" {
  project_id = data.betterado_project.example.id
}

output "artifact_type_names" {
  value = [for t in data.betterado_release_artifact_types.all.artifact_types : t.name]
}
