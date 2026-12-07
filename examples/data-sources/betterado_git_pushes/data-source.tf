data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# The latest pushes that updated main, with the commits of each.
data "betterado_git_pushes" "example" {
  project_id       = data.betterado_project.example.id
  repository_id    = data.betterado_git_repository.example.id
  ref_name         = "refs/heads/main"
  max_results      = 10
  commits_per_push = 20
}

output "last_pusher" {
  value = data.betterado_git_pushes.example.pushes[0].pushed_by.display_name
}
