data "betterado_project" "example" {
  name = "ExampleProject"
}

# The commits that went into a run...
data "betterado_build_changes" "run" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

# ...or the changes between two runs of one pipeline.
data "betterado_build_changes" "between" {
  project_id    = data.betterado_project.example.id
  from_build_id = 120
  to_build_id   = 129
}

output "commit_messages" {
  value = [for c in data.betterado_build_changes.run.changes : c.message]
}
