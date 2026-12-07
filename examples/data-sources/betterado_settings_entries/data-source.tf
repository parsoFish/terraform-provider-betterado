data "betterado_project" "example" {
  name = "Contoso Web"
}

# The entries every user of the organization sees.
data "betterado_settings_entries" "organization" {}

# The entries of one project, under a key prefix.
data "betterado_settings_entries" "pipelines" {
  scope_name  = "project"
  scope_value = data.betterado_project.example.id
  key         = "Pipelines"
}

output "pipeline_general_settings" {
  value = try(jsondecode(data.betterado_settings_entries.pipelines.entries["General/Settings"]), null)
}
