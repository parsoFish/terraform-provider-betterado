# GitLab service connection using a username and an API token.
resource "betterado_serviceendpoint_gitlab" "example" {
  project_id            = var.project_id
  service_endpoint_name = "my-gitlab"
  url                   = "https://gitlab.example.com"
  username              = "myuser"
  api_token             = var.gitlab_token
  description           = "GitLab connection"
}

variable "project_id" {
  type = string
}

variable "gitlab_token" {
  type      = string
  sensitive = true
}
