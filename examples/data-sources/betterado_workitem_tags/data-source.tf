data "betterado_project" "example" {
  name = "example-project"
}

# The work item tags defined in the project.
data "betterado_workitem_tags" "example" {
  project_id = data.betterado_project.example.id
}
