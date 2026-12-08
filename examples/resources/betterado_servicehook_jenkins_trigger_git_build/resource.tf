data "betterado_project" "example" {
  name = "ExampleProject"
}

# Trigger the Jenkins builds of a Git repository when code is pushed.
resource "betterado_servicehook_jenkins_trigger_git_build" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  server_base_url = "https://jenkins.example.com"
  username        = "ci-user"
  password        = var.jenkins_api_token # kept from this configuration; the service never returns it
}

variable "jenkins_api_token" {
  type        = string
  description = "Jenkins API token of the user."
  sensitive   = true
}
