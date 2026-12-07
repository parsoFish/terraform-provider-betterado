data "betterado_project" "example" {
  name = "ExampleProject"
}

variable "approval_id" {
  description = "ID of a pending approval, for example the one a pipeline run is waiting at."
  type        = string
}

# Three ways to decide a pending approval; use one of them per approval.

# Approve a pending approval.
resource "betterado_pipeline_approval" "approve" {
  project_id  = data.betterado_project.example.id
  approval_id = var.approval_id
  status      = "approved"
  comment     = "Reviewed and approved with Terraform."
}

# Defer a pending approval; the service accepts a date up to 30 days ahead.
# Changing status to "approved" later decides the same approval in place.
resource "betterado_pipeline_approval" "defer" {
  project_id  = data.betterado_project.example.id
  approval_id = var.approval_id
  status      = "deferred"
  deferred_to = "2030-01-02T03:04:05Z"
  comment     = "Waiting for the change window."
}

# Hand a pending approval to another approver: pending status plus reassign_to.
resource "betterado_pipeline_approval" "reassign" {
  project_id  = data.betterado_project.example.id
  approval_id = var.approval_id
  status      = "pending"
  reassign_to = "00000000-0000-0000-0000-000000000000"
  comment     = "Handing over to the release manager."
}
