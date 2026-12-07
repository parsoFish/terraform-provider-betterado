data "betterado_agent_cloud_types" "example" {}

output "agent_cloud_type_names" {
  value = [for cloud_type in data.betterado_agent_cloud_types.example.cloud_types : cloud_type.name]
}
