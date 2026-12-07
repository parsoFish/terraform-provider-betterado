data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_agent_artifacts" "example" {
  project_id = data.betterado_project.example.id
  release_id = 42
}

output "artifact_versions" {
  value = { for artifact in data.betterado_release_agent_artifacts.example.artifacts : artifact.alias => artifact.version }
}
