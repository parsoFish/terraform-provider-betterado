data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_agent_queue" "example" {
  project_id = data.betterado_project.example.id
  name       = "Azure Pipelines"
}

# Look a queue up by id instead of by name.
data "betterado_agent_queue" "by_id" {
  project_id = data.betterado_project.example.id
  queue_id   = data.betterado_agent_queue.example.queue_id
}
