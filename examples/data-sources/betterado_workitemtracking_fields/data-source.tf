data "betterado_project" "example" {
  name = "Example Project"
}

# Every field of the organization.
data "betterado_workitemtracking_fields" "organization" {}

# The fields that exist in one project.
data "betterado_workitemtracking_fields" "project" {
  project_id = data.betterado_project.example.id
}

output "identity_fields" {
  value = [for f in data.betterado_workitemtracking_fields.organization.fields : f.reference_name if f.is_identity]
}
