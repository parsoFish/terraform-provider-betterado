data "betterado_project" "example" {
  name = "ExampleProject"
}

# Trigger a parameterised Jenkins build when code is pushed.
resource "betterado_servicehook_jenkins_trigger_generic_build" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  server_base_url = "https://jenkins.example.com"
  username        = "ci-user"
  password        = var.jenkins_api_token # kept from this configuration; the service never returns it

  build_name          = "example-build"
  build_parameterized = true
  build_params        = "branch:main\nenvironment:production"
}

variable "jenkins_api_token" {
  type        = string
  description = "Jenkins API token of the user."
  sensitive   = true
}
