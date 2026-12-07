data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_pipelines" "example" {
  project_id = data.betterado_project.example.id
}

output "pipeline_names" {
  value = [for p in data.betterado_pipelines.example.pipelines : p.name]
}
