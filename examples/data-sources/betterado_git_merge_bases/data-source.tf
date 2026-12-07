data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_commits" "main" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  branch        = "main"
  max_commits   = 1
}

data "betterado_git_commits" "feature" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  branch        = "feature/my-change"
  max_commits   = 1
}

# The commit the feature branch was branched from.
data "betterado_git_merge_bases" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  commit_id       = data.betterado_git_commits.main.commit_ids[0]
  other_commit_id = data.betterado_git_commits.feature.commit_ids[0]
}

output "branched_from" {
  value = data.betterado_git_merge_bases.example.merge_base_commit_id
}
