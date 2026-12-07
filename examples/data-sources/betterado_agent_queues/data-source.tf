data "betterado_project" "example" {
  name = "Example Project"
}

# Every agent queue of the project.
data "betterado_agent_queues" "all" {
  project_id = data.betterado_project.example.id
}

# Only the queues with these names (queue_ids and pool_ids filter the same way;
# at most one of the three may be set).
data "betterado_agent_queues" "by_name" {
  project_id  = data.betterado_project.example.id
  queue_names = ["Azure Pipelines", "Default"]
}

# Only the queues the calling identity may use.
data "betterado_agent_queues" "usable" {
  project_id    = data.betterado_project.example.id
  action_filter = "use"
}

output "usable_queue_names" {
  value = [for q in data.betterado_agent_queues.usable.queues : q.name]
}
