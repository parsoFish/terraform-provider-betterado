data "betterado_elastic_pools" "all" {}

output "elastic_pool_ids" {
  value = [for pool in data.betterado_elastic_pools.all.elastic_pools : pool.pool_id]
}
