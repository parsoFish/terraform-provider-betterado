variable "project_id" {
  description = "The Azure DevOps project ID"
  type        = string
}

variable "repository_id" {
  description = "The Git repository ID"
  type        = string
}

# Generate a security token for a specific Git repository
data "betterado_security_namespace_token" "git_repo" {
  namespace_name = "Git Repositories"
  identifiers = {
    project_id    = var.project_id
    repository_id = var.repository_id
  }
}

output "git_repo_token" {
  value = data.betterado_security_namespace_token.git_repo.token
}

# The token of a service connection, for betterado_security_permissions
variable "service_endpoint_id" {
  description = "The service connection ID"
  type        = string
}

data "betterado_security_namespace_token" "service_endpoint" {
  namespace_name = "ServiceEndpoints"
  identifiers = {
    project_id          = var.project_id
    service_endpoint_id = var.service_endpoint_id
  }
}

# The token of an environment
variable "environment_id" {
  description = "The environment ID"
  type        = number
}

data "betterado_security_namespace_token" "environment" {
  namespace_name = "Environment"
  identifiers = {
    project_id     = var.project_id
    environment_id = var.environment_id
  }
}

# Ask a namespace which identifiers it takes instead of building a token
data "betterado_security_namespace_token" "library_info" {
  namespace_name         = "Library"
  return_identifier_info = true
}
