data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_group" "operators" {
  scope        = data.betterado_project.example.id
  display_name = "Pool operators"
}

resource "betterado_agent_pool" "example" {
  name           = "self-hosted"
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

# Permissions on an organisation agent pool.
resource "betterado_agent_pool_permissions" "pool" {
  agent_pool_id = betterado_agent_pool.example.id
  principal     = betterado_group.operators.descriptor

  permissions = {
    View   = "allow"
    Listen = "allow"
    Manage = "deny"
  }
}

resource "betterado_agent_queue" "example" {
  project_id    = data.betterado_project.example.id
  agent_pool_id = betterado_agent_pool.example.id
}

# Permissions on the agent queue of that pool in a project. Leave out queue_id to
# set them on every agent queue of the project.
resource "betterado_agent_pool_permissions" "queue" {
  project_id = data.betterado_project.example.id
  queue_id   = betterado_agent_queue.example.id
  principal  = betterado_group.operators.descriptor

  permissions = {
    View = "allow"
    Use  = "allow"
  }
}
