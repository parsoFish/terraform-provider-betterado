data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_case_enforcement" "example" {
  project_id              = data.betterado_project.example.id
  repository_ids          = [data.betterado_git_repository.example.id]
  enforce_consistent_case = true
}

data "betterado_repository_policy_case_enforcement" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_repository_policy_case_enforcement.example.id
}

output "case_enforcement_revision" {
  value = data.betterado_repository_policy_case_enforcement.example.revision
}
