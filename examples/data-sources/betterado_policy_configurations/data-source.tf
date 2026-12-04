data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_policy_types" "example" {
  project_id = data.betterado_project.example.id
}

# Every policy configuration of the project, including those created outside Terraform.
data "betterado_policy_configurations" "all" {
  project_id = data.betterado_project.example.id
}

# Only the configurations of one policy type.
data "betterado_policy_configurations" "build" {
  project_id     = data.betterado_project.example.id
  policy_type_id = one([for t in data.betterado_policy_types.example.policy_types : t.id if t.display_name == "Build"])
}

output "blocking_build_policies" {
  value = [for c in data.betterado_policy_configurations.build.configurations : c.id if c.blocking]
}
