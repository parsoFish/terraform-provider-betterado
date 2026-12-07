resource "betterado_variable_group" "example" {
  project_id   = var.project_id
  name         = "my-variable-group"
  description  = "Shared pipeline variables"
  allow_access = true

  variable {
    name  = "environment"
    value = "staging"
  }

  variable {
    name         = "api_token"
    is_secret    = true
    secret_value = var.api_token
  }
}

variable "project_id" {
  type = string
}

variable "api_token" {
  type      = string
  sensitive = true
}
