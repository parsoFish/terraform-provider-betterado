data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_file_containers" "build" {
  scope         = data.betterado_project.example.id
  artifact_uris = ["vstfs:///Build/Build/17"]
}

# The files and folders of the first container.
data "betterado_file_container_items" "example" {
  container_id = data.betterado_file_containers.build.containers[0].id
  scope        = data.betterado_project.example.id
}

output "paths" {
  value = [for i in data.betterado_file_container_items.example.items : i.path]
}
