# Read which features (boards, repositories, pipelines, testplans, artifacts)
# are enabled on a project, without managing them.
data "betterado_project_features" "example" {
  project_id = "00000000-0000-0000-0000-000000000000"
}

output "boards_state" {
  value = data.betterado_project_features.example.features["boards"]
}
