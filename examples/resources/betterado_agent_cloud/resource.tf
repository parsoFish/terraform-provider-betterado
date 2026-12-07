variable "agent_cloud_shared_secret" {
  type      = string
  sensitive = true
}

resource "betterado_agent_cloud" "example" {
  name = "example-cloud"
  type = "Example Cloud"

  acquire_agent_endpoint            = "https://agents.example.com/acquire"
  release_agent_endpoint            = "https://agents.example.com/release"
  get_agent_definition_endpoint     = "https://agents.example.com/definitions"
  get_agent_request_status_endpoint = "https://agents.example.com/status"
  get_account_parallelism_endpoint  = "https://agents.example.com/parallelism"

  acquisition_timeout = 20
  max_parallelism     = 10

  # At least 16 characters; the service never returns it.
  shared_secret = var.agent_cloud_shared_secret
}

# Let an agent pool draw its agents from the cloud.
resource "betterado_agent_pool" "from_cloud" {
  name           = "example-cloud-pool"
  agent_cloud_id = betterado_agent_cloud.example.agent_cloud_id
}
