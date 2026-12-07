# Jenkins service connection using a username and password.
resource "betterado_serviceendpoint_jenkins" "example" {
  project_id             = var.project_id
  service_endpoint_name  = "my-jenkins"
  url                    = "https://jenkins.example.com"
  username               = "myuser"
  password               = var.jenkins_password
  accept_untrusted_certs = false
  description            = "Jenkins connection"
}

variable "project_id" {
  type = string
}

variable "jenkins_password" {
  type      = string
  sensitive = true
}
