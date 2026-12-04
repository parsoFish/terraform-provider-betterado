data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# The commits of the main branch that changed one file, newest first.
data "betterado_git_commits" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  branch        = "main"
  path          = "/README.md"
  from_date     = "2026-01-01T00:00:00Z"
  max_commits   = 20
}

# The commits a feature branch holds beyond main.
data "betterado_git_commits" "ahead" {
  project_id     = data.betterado_project.example.id
  repository_id  = data.betterado_git_repository.example.id
  branch         = "main"
  compare_branch = "feature/my-change"
}

output "latest_commit_id" {
  value = data.betterado_git_commits.example.commit_ids[0]
}
