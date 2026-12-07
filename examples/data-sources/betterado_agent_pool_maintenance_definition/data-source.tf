data "betterado_agent_pool" "example" {
  name = "example-pool"
}

# A pool has one maintenance definition: definition_id is only needed when it has several.
data "betterado_agent_pool_maintenance_definition" "example" {
  pool_id = data.betterado_agent_pool.example.pool_id
}

output "maintenance_days" {
  value = data.betterado_agent_pool_maintenance_definition.example.days_to_build
}
