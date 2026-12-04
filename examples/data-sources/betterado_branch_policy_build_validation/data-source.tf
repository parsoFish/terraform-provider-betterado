data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

data "betterado_build_definition" "example" {
  name       = "ExamplePipeline"
  project_id = data.betterado_project.example.id
}

resource "betterado_branch_policy_build_validation" "example" {
  project_id = data.betterado_project.example.id

  settings {
    build_definition_id = data.betterado_build_definition.example.id
    display_name        = "Build Validation"

    scope {
      repository_id  = data.betterado_git_repository.example.id
      repository_ref = "refs/heads/main"
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_build_validation" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_branch_policy_build_validation.example.id
}

output "build_validation_display_name" {
  value = data.betterado_branch_policy_build_validation.example.settings[0].display_name
}
