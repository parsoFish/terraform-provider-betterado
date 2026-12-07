data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_releases" "latest" {
  project_id    = data.betterado_project.example.id
  definition_id = 12
  top           = 1
}

# The work items linked to the latest release.
data "betterado_release_work_items" "example" {
  project_id = data.betterado_project.example.id
  release_id = data.betterado_releases.latest.releases[0].id
}

output "work_item_titles" {
  value = [for w in data.betterado_release_work_items.example.work_items : w.title]
}
