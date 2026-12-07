data "betterado_project" "example" {
  name = "MyProject"
}

# The release definition stages that use a task group.
data "betterado_release_definition_environments" "using_task_group" {
  project_id    = data.betterado_project.example.id
  task_group_id = "00000000-0000-0000-0000-000000000000"
}

output "stages_using_task_group" {
  value = [for e in data.betterado_release_definition_environments.using_task_group.environments : "${e.release_definition_name}/${e.definition_environment_name}"]
}
