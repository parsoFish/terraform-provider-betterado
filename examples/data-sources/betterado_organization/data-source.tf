data "betterado_organization" "current" {}

output "organization_region" {
  value = data.betterado_organization.current.preferred_region
}

output "collection_ids" {
  value = [for c in data.betterado_organization.current.collections : c.id]
}
