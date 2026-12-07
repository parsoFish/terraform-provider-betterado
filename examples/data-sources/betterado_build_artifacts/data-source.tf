data "betterado_project" "example" {
  name = "ExampleProject"
}

# Every artifact a run published...
data "betterado_build_artifacts" "all" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

# ...or one by name (an artifact that does not exist is an error).
data "betterado_build_artifacts" "drop" {
  project_id = data.betterado_project.example.id
  build_id   = 129
  name       = "drop"
}

output "artifact_names" {
  value = [for a in data.betterado_build_artifacts.all.artifacts : a.name]
}
