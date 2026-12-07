data "betterado_project" "example" {
  name = "Contoso Web"
}

resource "betterado_deployment_group" "example" {
  project_id = data.betterado_project.example.id
  name       = "web-servers"
}

# Every online target of the group that carries both tags.
data "betterado_deployment_targets" "online_web" {
  project_id          = data.betterado_project.example.id
  deployment_group_id = betterado_deployment_group.example.id
  tags                = ["web", "prod"]
  agent_status        = "online"
  enabled             = true
}

output "online_web_target_names" {
  value = [for t in data.betterado_deployment_targets.online_web.targets : t.name]
}
