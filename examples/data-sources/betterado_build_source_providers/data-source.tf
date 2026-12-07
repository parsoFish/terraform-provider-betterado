data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_source_providers" "example" {
  project_id = data.betterado_project.example.id
}

output "source_provider_names" {
  value = [for p in data.betterado_build_source_providers.example.providers : p.name]
}
