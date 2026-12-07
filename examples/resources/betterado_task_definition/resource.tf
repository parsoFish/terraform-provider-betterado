# A task package: a zip file with the task.json manifest at its root.
resource "betterado_task_definition" "example" {
  package_path = "${path.module}/greeter-task.zip"
}
