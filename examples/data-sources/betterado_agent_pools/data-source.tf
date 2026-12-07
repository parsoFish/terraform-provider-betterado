# Every agent pool of the organization
data "betterado_agent_pools" "all" {}

# Only the deployment pools the caller may manage
data "betterado_agent_pools" "managed" {
  pool_type     = "deployment"
  action_filter = "manage"
}

# One pool by name
data "betterado_agent_pools" "default" {
  name = "Default"
}

# Specific pools by ID
data "betterado_agent_pools" "selected" {
  ids = [1, 2]
}

output "pool_names" {
  value = [for pool in data.betterado_agent_pools.all.agent_pools : pool.name]
}
