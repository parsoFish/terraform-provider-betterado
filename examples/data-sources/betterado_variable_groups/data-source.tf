data "betterado_project" "example" {
  name = "Example Project"
}

# Every variable group of the project that the caller may manage.
data "betterado_variable_groups" "managed" {
  project_id    = data.betterado_project.example.id
  action_filter = "manage"
}

# The group with one name; a leading or trailing * is a wildcard.
data "betterado_variable_groups" "release_config" {
  project_id = data.betterado_project.example.id
  name       = "release-*"
}

output "managed_variable_group_names" {
  value = [for group in data.betterado_variable_groups.managed.variable_groups : group.name]
}
