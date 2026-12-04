data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_author_email_pattern" "example" {
  project_id            = data.betterado_project.example.id
  repository_ids        = [data.betterado_git_repository.example.id]
  author_email_patterns = ["*@mycompany.com"]
}

data "betterado_repository_policy_author_email_pattern" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_repository_policy_author_email_pattern.example.id
}

output "author_email_patterns" {
  value = data.betterado_repository_policy_author_email_pattern.example.author_email_patterns
}
