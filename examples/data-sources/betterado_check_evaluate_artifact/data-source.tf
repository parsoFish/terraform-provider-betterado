data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_check_evaluate_artifact" "example" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "policy" {
  value = data.betterado_check_evaluate_artifact.example.policy_content
}
