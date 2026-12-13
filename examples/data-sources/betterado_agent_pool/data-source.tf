data "betterado_agent_pool" "example" {
  name = "fabrikam-self-hosted"
}

output "agent_pool_id" {
  value = data.betterado_agent_pool.example.pool_id
}
