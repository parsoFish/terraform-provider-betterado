data "betterado_agent_clouds" "example" {}

output "agent_cloud_names" {
  value = [for cloud in data.betterado_agent_clouds.example.agent_clouds : cloud.name]
}
