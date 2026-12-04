data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_branch_policy_status_check" "example" {
  project_id = data.betterado_project.example.id
  policy_id  = 42
}

output "status_check_name" {
  value = data.betterado_branch_policy_status_check.example.settings[0].name
}
