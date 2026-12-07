data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_run_properties" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

# Only some of the properties.
data "betterado_build_run_properties" "owner" {
  project_id = data.betterado_project.example.id
  build_id   = 129
  filter     = ["team.owner"]
}

output "run_properties" {
  value = data.betterado_build_run_properties.example.properties
}
