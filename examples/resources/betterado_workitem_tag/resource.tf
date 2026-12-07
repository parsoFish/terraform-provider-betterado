data "betterado_project" "example" {
  name = "my-project"
}

# A tag definition exists once a work item carries the tag.
resource "betterado_workitem" "tagged" {
  project_id = data.betterado_project.example.id
  title      = "Carries the release-blocker tag"
  type       = "Task"
  tags       = ["release-blocker"]

  lifecycle {
    # Renaming the tag below renames it on the work item too.
    ignore_changes = [tags]
  }
}

# Adopt the tag; change `name` to rename it everywhere it is used.
resource "betterado_workitem_tag" "example" {
  project_id = data.betterado_project.example.id
  name       = "release-blocker"

  depends_on = [betterado_workitem.tagged]
}
