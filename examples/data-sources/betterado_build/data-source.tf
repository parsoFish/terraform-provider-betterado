data "betterado_project" "example" {
  name = "MyProject"
}

# A run by its ID.
data "betterado_build" "by_id" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

# The latest run of a pipeline definition, given by its ID or its name with an optional folder path.
data "betterado_build" "latest" {
  project_id  = data.betterado_project.example.id
  definition  = "\\MyFolder\\My Pipeline"
  branch_name = "refs/heads/main"
}

output "latest_build_number" {
  value = data.betterado_build.latest.build_number
}

output "latest_source_version" {
  value = data.betterado_build.latest.source_version
}
