data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "parent" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# Forks of the repository in the organisation's own project collection.
data "betterado_git_repository_forks" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.parent.id
}

output "fork_names" {
  value = [for f in data.betterado_git_repository_forks.example.forks : "${f.project_name}/${f.name}"]
}
