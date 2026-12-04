data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyRepo"
}

resource "betterado_build_definition" "upstream" {
  project_id = data.betterado_project.example.id
  name       = "Upstream Pipeline"

  repository {
    repo_type   = "TfsGit"
    repo_id     = data.betterado_git_repository.example.id
    branch_name = data.betterado_git_repository.example.default_branch
    yml_path    = "upstream.yml"
  }
}

resource "betterado_variable_group" "example" {
  project_id   = data.betterado_project.example.id
  name         = "My Pipeline Variables"
  allow_access = true

  variable = [{
    name  = "environment"
    value = "production"
  }]
}

resource "betterado_build_definition" "example" {
  project_id = data.betterado_project.example.id
  name       = "My Pipeline"

  description                   = "Builds and tests MyRepo."
  build_number_format           = "$(Date:yyyyMMdd)$(Rev:.r)"
  badge_enabled                 = true
  job_timeout_in_minutes        = 45
  job_cancel_timeout_in_minutes = 10
  comment                       = "Managed by Terraform"
  demands                       = ["npm"]
  tags                          = ["nightly", "release"]
  variable_groups               = [betterado_variable_group.example.id]

  repository {
    repo_type   = "TfsGit"
    repo_id     = data.betterado_git_repository.example.id
    branch_name = data.betterado_git_repository.example.default_branch
    yml_path    = "azure-pipelines.yml"
  }

  variable {
    name  = "MY_VAR"
    value = "hello"
  }

  variable {
    name         = "MY_SECRET"
    is_secret    = true
    secret_value = "change-me"
  }

  ci_trigger {
    override {
      batch = true
      branch_filter {
        include = ["refs/heads/main"]
        exclude = ["refs/heads/experimental"]
      }
    }
  }

  # Queue this pipeline when the upstream pipeline completes.
  build_completion_trigger {
    definition_id             = betterado_build_definition.upstream.id
    requires_successful_build = true
    branch_filter {
      include = ["refs/heads/main"]
    }
  }

  # Build every weekday at 02:30 in the given time zone.
  schedules {
    days_to_build = ["Mon", "Tue", "Wed", "Thu", "Fri"]
    start_hours   = 2
    start_minutes = 30
    time_zone_id  = "GMT Standard Time"
    branch_filter {
      include = ["refs/heads/main"]
    }
  }
}
