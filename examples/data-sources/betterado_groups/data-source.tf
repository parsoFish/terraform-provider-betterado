data "betterado_project" "example" {
  name = "MyProject"
}

# List all groups in a project.
data "betterado_groups" "project_groups" {
  project_id = data.betterado_project.example.id
}

output "group_descriptors" {
  value = [for g in data.betterado_groups.project_groups.groups : g.descriptor]
}

# Restrict the listing to Azure DevOps groups (descriptor prefix `vssgp`) and read
# each group's description, subject kind and soft-delete flag.
data "betterado_groups" "devops_groups" {
  project_id    = data.betterado_project.example.id
  subject_types = ["vssgp"]
}

output "group_descriptions" {
  value = { for g in data.betterado_groups.devops_groups.groups : g.display_name => g.description }
}
