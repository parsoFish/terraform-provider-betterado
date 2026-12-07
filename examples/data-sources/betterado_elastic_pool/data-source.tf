data "betterado_elastic_pool" "example" {
  name = "example-elastic-pool"
}

# Look a pool up by id instead of by name.
data "betterado_elastic_pool" "by_id" {
  pool_id = data.betterado_elastic_pool.example.pool_id
}

output "elastic_pool_state" {
  value = data.betterado_elastic_pool.example.state
}
