data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_agent_queue" "example" {
  project_id = data.betterado_project.example.id
  name       = "Azure Pipelines"
}

# Which pipelines may use the queue?
data "betterado_pipeline_authorization" "example" {
  project_id  = data.betterado_project.example.id
  resource_id = data.betterado_agent_queue.example.id
  type        = "queue"
}

output "all_pipelines_authorized" {
  value = data.betterado_pipeline_authorization.example.authorized
}

output "authorized_pipeline_ids" {
  value = [for p in data.betterado_pipeline_authorization.example.pipelines : p.id]
}
