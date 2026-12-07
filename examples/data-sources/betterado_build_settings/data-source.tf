data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_settings" "example" {
  project_id = data.betterado_project.example.id
}

output "default_retention_days" {
  value = data.betterado_build_settings.example.default_retention_policy.days_to_keep
}

# Without project_id the organisation-wide settings are read.
data "betterado_build_settings" "organization" {}
