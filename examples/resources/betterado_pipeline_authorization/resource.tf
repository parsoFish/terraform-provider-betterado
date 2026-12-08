data "betterado_project" "example" {
  name = "MyProject"
}

resource "betterado_agent_pool" "example" {
  name           = "my-pool"
  auto_provision = false
  auto_update    = false
}

resource "betterado_agent_queue" "example" {
  project_id    = data.betterado_project.example.id
  agent_pool_id = betterado_agent_pool.example.id
}

resource "betterado_pipeline_authorization" "example" {
  project_id  = data.betterado_project.example.id
  resource_id = betterado_agent_queue.example.id
  type        = "queue"
}

# A betterado_resource_authorization (removed in 3.0.0) with authorized = true is carried over by a
# moved block (Terraform 1.8 or later); its definition_id is the pipeline_id here, and type is required.
# Delete the old resource block:
#
# moved {
#   from = betterado_resource_authorization.example
#   to   = betterado_pipeline_authorization.example
# }
#
# Older Terraform: run `terraform state rm betterado_resource_authorization.example`, then
# `terraform import betterado_pipeline_authorization.example '<project_id>/queue/<queue_id>'`
# (for a resource with a definition_id, `'<project_id>/queue/<queue_id>;pipeline_id=<definition_id>'`;
# keep the quotes, a shell ends the command at a `;`).
