data "betterado_project" "example" {
  name = "my-project"
}

# By name.
data "betterado_workitem_tag" "by_name" {
  project_id = data.betterado_project.example.id
  name       = "release-blocker"
}

# By ID.
data "betterado_workitem_tag" "by_id" {
  project_id = data.betterado_project.example.id
  id         = data.betterado_workitem_tag.by_name.id
}

output "tag_last_updated" {
  value = data.betterado_workitem_tag.by_name.last_updated
}
