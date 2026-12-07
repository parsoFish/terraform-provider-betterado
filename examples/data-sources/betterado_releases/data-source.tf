data "betterado_project" "example" {
  name = "MyProject"
}

# Every release of the project, newest first.
data "betterado_releases" "all" {
  project_id = data.betterado_project.example.id
}

# The ten most recent active releases of one release definition.
data "betterado_releases" "recent" {
  project_id    = data.betterado_project.example.id
  definition_id = 12
  status        = "active"
  top           = 10
}

output "release_names" {
  value = [for r in data.betterado_releases.recent.releases : r.name]
}
