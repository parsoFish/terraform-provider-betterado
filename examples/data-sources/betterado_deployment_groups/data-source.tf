data "betterado_project" "example" {
  name = "Example Project"
}

# Every deployment group of the project.
data "betterado_deployment_groups" "all" {
  project_id = data.betterado_project.example.id
}

# Narrow the list: by name, by id, by what the caller may do, and fill
# machine_tags with the tags of the deployment targets.
data "betterado_deployment_groups" "web" {
  project_id    = data.betterado_project.example.id
  name          = "web-servers"
  action_filter = "manage"
  expand        = "tags"
}

output "deployment_group_names" {
  value = [for g in data.betterado_deployment_groups.all.deployment_groups : g.name]
}
