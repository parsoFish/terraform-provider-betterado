data "betterado_project" "example" {
  name = "Example Project"
}

# Every policy type the project offers.
data "betterado_policy_types" "example" {
  project_id = data.betterado_project.example.id
}

# Resolve a policy type ID by its display name.
output "build_policy_type_id" {
  value = one([for t in data.betterado_policy_types.example.policy_types : t.id if t.display_name == "Build"])
}
