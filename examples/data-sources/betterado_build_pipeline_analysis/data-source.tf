data "betterado_project" "example" {
  name = "MyProject"
}

# Needs pipeline failure analysis to be enabled for the organization and the project.
data "betterado_build_pipeline_analysis" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

output "failure_analysis" {
  value = jsondecode(data.betterado_build_pipeline_analysis.example.analysis_json)
}
