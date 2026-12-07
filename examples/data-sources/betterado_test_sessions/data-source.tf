data "betterado_project" "example" {
  name = "ExampleProject"
}

# The completed sessions of every user in the project from the last 30 days.
data "betterado_test_sessions" "example" {
  project_id                      = data.betterado_project.example.id
  period                          = 30
  all_sessions                    = true
  include_only_completed_sessions = true
}

output "session_titles" {
  value = [for s in data.betterado_test_sessions.example.sessions : s.title]
}
