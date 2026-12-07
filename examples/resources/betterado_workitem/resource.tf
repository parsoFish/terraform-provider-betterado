data "betterado_project" "example" {
  name = "my-project"
}

resource "betterado_workitem" "related" {
  project_id = data.betterado_project.example.id
  type       = "Task"
  title      = "A related work item"
}

resource "betterado_workitem" "example" {
  project_id  = data.betterado_project.example.id
  type        = "User Story"
  title       = "My example work item"
  description = "Created by Terraform."
  state       = "Active"
  assigned_to = "someone@example.com"
  tags        = ["terraform", "example"]

  # Link to other work items and to the outside world.
  relation = [
    {
      rel     = "System.LinkTypes.Related"
      target  = betterado_workitem.related.id
      comment = "see also"
    },
    {
      rel    = "Hyperlink"
      target = "https://example.com/spec"
    },
  ]

  # Attach a file.
  attachment = [
    {
      file_name      = "notes.txt"
      content_base64 = base64encode("Attached by Terraform.")
    },
  ]

  # Remove the work item permanently on destroy instead of moving it to the recycle bin.
  destroy_on_delete = true
}
