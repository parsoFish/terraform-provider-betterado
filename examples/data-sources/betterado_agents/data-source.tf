data "betterado_agent_pool" "hosted" {
  name = "Hosted"
}

# Every agent of the pool.
data "betterado_agents" "all" {
  pool_id = data.betterado_agent_pool.hosted.pool_id
}

# One agent by name, with its capabilities and job history.
data "betterado_agents" "named" {
  pool_id                        = data.betterado_agent_pool.hosted.pool_id
  agent_name                     = data.betterado_agents.all.agents[0].name
  include_capabilities           = true
  include_assigned_request       = true
  include_last_completed_request = true
}

# Only the agents that can satisfy a demand.
data "betterado_agents" "with_git" {
  pool_id = data.betterado_agent_pool.hosted.pool_id
  demands = ["git"]
}
