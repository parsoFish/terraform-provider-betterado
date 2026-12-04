data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_environment" "example" {
  name       = "ExampleEnvironment"
  project_id = data.betterado_project.example.id
}

resource "betterado_check_azure_function" "example" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = data.betterado_environment.example.id
  target_resource_type = "environment"
  display_name         = "Azure Function Gate"

  function_url = "https://example.azurewebsites.net/api/gate"
  function_key = var.function_key
  method       = "POST"
  body         = jsonencode({ environment = "production" })

  completion_event = "ApiResponse"
  success_criteria = "eq(root['status'], 'approved')"
  retry_interval   = 20
  timeout          = 1440
}

variable "function_key" {
  type      = string
  sensitive = true
}
