data "betterado_project" "example" {
  name = "Example Project"
}

# The history from the project's current revision on; omit min_revision for the whole
# history, which is thousands of rows on an organisation that has created many projects.
data "betterado_project_history" "example" {
  min_revision = data.betterado_project.example.revision
}

output "revisions" {
  value = [for p in data.betterado_project_history.example.projects : "${p.name}@${p.revision}"]
}
