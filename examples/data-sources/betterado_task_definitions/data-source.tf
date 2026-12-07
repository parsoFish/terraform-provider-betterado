# The whole task catalogue of the organisation.
data "betterado_task_definitions" "all" {}

# Every version of the Bash task.
data "betterado_task_definitions" "bash" {
  name = "Bash"
}

# The tasks that can be used in a release pipeline.
data "betterado_task_definitions" "release" {
  visibility = ["Release"]
}

output "bash_versions" {
  value = [for task in data.betterado_task_definitions.bash.task_definitions : task.version]
}
