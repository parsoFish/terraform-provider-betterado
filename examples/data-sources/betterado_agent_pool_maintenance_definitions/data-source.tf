resource "betterado_agent_pool" "example" {
  name = "example-pool"
}

data "betterado_agent_pool_maintenance_definitions" "example" {
  pool_id = betterado_agent_pool.example.id
}

output "maintenance_enabled" {
  value = [for def in data.betterado_agent_pool_maintenance_definitions.example.definitions : def.enabled]
}
