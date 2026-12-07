data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_build_definition" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExamplePipeline"
}

# The ten most recent failed builds of one pipeline on the main branch.
data "betterado_builds" "failed" {
  project_id     = data.betterado_project.example.id
  definition_ids = [data.betterado_build_definition.example.definition_id]
  branch_name    = "refs/heads/main"
  status_filter  = "completed"
  result_filter  = "failed"
  query_order    = "finishTimeDescending"
  top            = 10
}

output "failed_build_numbers" {
  value = [for b in data.betterado_builds.failed.builds : b.build_number]
}
