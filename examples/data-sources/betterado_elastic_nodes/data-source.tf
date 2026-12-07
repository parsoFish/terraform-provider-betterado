data "betterado_elastic_pools" "all" {}

# The nodes of the first elastic pool, narrowed to the ones that are idle.
data "betterado_elastic_nodes" "idle" {
  pool_id = data.betterado_elastic_pools.all.elastic_pools[0].pool_id
  state   = "idle"
}

output "idle_node_names" {
  value = [for node in data.betterado_elastic_nodes.idle.nodes : node.name]
}
