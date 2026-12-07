# The latest version of the built-in PowerShell task.
data "betterado_task_definition" "powershell" {
  task_id = "e213ff0f-5d5c-4791-802d-52ea3e7be1f1"
}

# One version of it.
data "betterado_task_definition" "powershell_2" {
  task_id = "e213ff0f-5d5c-4791-802d-52ea3e7be1f1"
  version = "2.0.0"
}

output "powershell_inputs" {
  value = [for input in data.betterado_task_definition.powershell.inputs : input.name]
}
