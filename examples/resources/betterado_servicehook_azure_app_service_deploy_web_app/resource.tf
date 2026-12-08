data "betterado_project" "example" {
  name = "ExampleProject"
}

# Deploy a web app in Azure App Service on every push.
resource "betterado_servicehook_azure_app_service_deploy_web_app" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  url                 = "https://example.scm.azurewebsites.net/deploy"
  basic_auth_username = "deployer"
  basic_auth_password = var.deploy_password # kept from this configuration; the service never returns it
}

variable "deploy_password" {
  type        = string
  description = "Password of the App Service deployment user."
  sensitive   = true
}
