data "betterado_agent_pool" "hosted" {
  name = "Azure Pipelines"
}

# Look an agent up by its ID ...
data "betterado_agent" "by_id" {
  pool_id  = data.betterado_agent_pool.hosted.pool_id
  agent_id = 9
}

# ... or by its name.
data "betterado_agent" "by_name" {
  pool_id = data.betterado_agent_pool.hosted.pool_id
  name    = "Hosted Agent 1"
}

output "agent_status" {
  value = data.betterado_agent.by_id.status
}
