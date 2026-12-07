data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_run_tags" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

output "run_tags" {
  value = data.betterado_build_run_tags.example.tags
}
