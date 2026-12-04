# On Azure DevOps Services the organization is the only collection.
data "betterado_project_collections" "all" {}

data "betterado_project_collection" "example" {
  collection_id = data.betterado_project_collections.all.collections[0].collection_id
}

# Or by name.
data "betterado_project_collection" "by_name" {
  name = "my-organization"
}

output "collection_state" {
  value = data.betterado_project_collection.example.state
}
