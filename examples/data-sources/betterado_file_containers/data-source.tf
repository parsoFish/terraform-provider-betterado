data "betterado_project" "example" {
  name = "ExampleProject"
}

# Every file container of one project...
data "betterado_file_containers" "project" {
  scope = data.betterado_project.example.id
}

# ...or the container of one build.
data "betterado_file_containers" "build" {
  scope         = data.betterado_project.example.id
  artifact_uris = ["vstfs:///Build/Build/17"]
}

output "container_ids" {
  value = [for c in data.betterado_file_containers.project.containers : c.id]
}
