data "betterado_deployment_target" "by_id" {
  project_id          = "00000000-0000-0000-0000-000000000000"
  deployment_group_id = 12
  target_id           = 345
}

data "betterado_deployment_target" "by_name" {
  project_id          = "00000000-0000-0000-0000-000000000000"
  deployment_group_id = 12
  name                = "web-01"
}

output "target_tags" {
  value = data.betterado_deployment_target.by_id.tags
}

output "agent_status" {
  value = data.betterado_deployment_target.by_name.agent.status
}
