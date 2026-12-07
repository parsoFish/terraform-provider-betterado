# Every organisation has the internal "Azure Pipelines" cloud (id 1).
data "betterado_agent_cloud" "by_id" {
  agent_cloud_id = 1
}

data "betterado_agent_cloud" "by_name" {
  name = "Azure Pipelines"
}

output "azure_pipelines_cloud_uuid" {
  value = data.betterado_agent_cloud.by_id.id
}
