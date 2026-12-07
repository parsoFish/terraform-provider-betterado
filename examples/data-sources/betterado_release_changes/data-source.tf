data "betterado_project" "example" {
  name = "MyProject"
}

# The commits that went into release 12 since the previous release.
data "betterado_release_changes" "example" {
  project_id = data.betterado_project.example.id
  release_id = 12
}

output "commit_messages" {
  value = [for c in data.betterado_release_changes.example.changes : c.message]
}
