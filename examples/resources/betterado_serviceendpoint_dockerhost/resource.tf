resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_dockerhost" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Docker Host Connection"
  description           = "Managed by Terraform"
  url                   = "tcp://docker.example.com:2376"
  ca_certificate        = var.docker_ca_certificate
  client_certificate    = var.docker_client_certificate
  client_key            = var.docker_client_key
}

variable "docker_ca_certificate" {
  type        = string
  description = "PEM content of the certificate authority certificate."
}

variable "docker_client_certificate" {
  type        = string
  description = "PEM content of the client certificate."
}

variable "docker_client_key" {
  type        = string
  description = "PEM content of the client key."
  sensitive   = true
}
