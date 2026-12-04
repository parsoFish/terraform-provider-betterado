data "betterado_project_collections" "all" {}

output "collection_names" {
  value = [for c in data.betterado_project_collections.all.collections : c.name]
}
