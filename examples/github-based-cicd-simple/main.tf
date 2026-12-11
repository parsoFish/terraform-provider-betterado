
# Make sure to set the following environment variables:
#   AZDO_PERSONAL_ACCESS_TOKEN
#   AZDO_ORG_SERVICE_URL
terraform {
  required_providers {
    betterado = {
      source  = "parsoFish/betterado"
      version = "~> 3.0"
    }
  }
}

resource "betterado_project" "project" {
  name               = "Sample Project"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_serviceendpoint_github" "github_serviceendpoint" {
  project_id            = betterado_project.project.id
  service_endpoint_name = "GitHub Service Connection"
  auth_oauth {
    # The ID of an existing GitHub OAuth configuration of the organization.
    oauth_configuration_id = "00000000-0000-0000-0000-000000000000"
  }
}

resource "betterado_build_definition" "nightly_build" {
  project_id      = betterado_project.project.id
  agent_pool_name = "Azure Pipelines"
  name            = "Nightly Build"
  path            = "\\"

  repository {
    repo_type             = "GitHub"
    repo_id               = "my-github-account/my-repository" # replace with a repository that holds the pipeline file
    branch_name           = "main"
    yml_path              = "azure-pipelines.yml"
    service_connection_id = betterado_serviceendpoint_github.github_serviceendpoint.id
  }
}
