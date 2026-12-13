data "betterado_project" "example" {
  name = "ExampleProject"
}

# Send an HTTP request to a workplace messaging app on every push.
resource "betterado_servicehook_workplace_messaging_apps_http_request" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  url                 = "https://chat.example.com/hooks/azure-devops"
  basic_auth_username = "notifier"
  basic_auth_password = var.hook_password # kept from this configuration; the service never returns it
  http_headers        = "X-Source: azure-devops"
}

variable "hook_password" {
  type        = string
  description = "Password the receiving app expects with the request."
  sensitive   = true
}
