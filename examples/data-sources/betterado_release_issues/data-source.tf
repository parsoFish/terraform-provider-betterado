data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_issues" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 175
}

output "release_issue_messages" {
  value = [for issue in data.betterado_release_issues.example.issues : issue.message]
}
