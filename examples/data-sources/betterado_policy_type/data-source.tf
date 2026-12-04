data "betterado_project" "example" {
  name = "Example Project"
}

# The built-in "Minimum number of reviewers" policy type.
data "betterado_policy_type" "example" {
  project_id = data.betterado_project.example.id
  id         = "fa4e907d-c16b-4a4c-9dfa-4906e5d171dd"
}

output "policy_type_name" {
  value = data.betterado_policy_type.example.display_name
}
