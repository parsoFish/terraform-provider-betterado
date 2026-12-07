data "betterado_project" "example" {
  name = "MyProject"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Platform"
}

resource "betterado_iteration" "example" {
  project_id = data.betterado_project.example.id
  name       = "Releases"
}

# Every team has settings from the day it is created: this resource adopts them and
# sets what is named here. An attribute left out keeps the team's value.
resource "betterado_team_settings" "example" {
  project_id = data.betterado_project.example.id
  team_id    = betterado_team.example.id

  bugs_behavior        = "asRequirements"
  working_days         = ["monday", "tuesday", "wednesday", "thursday"]
  backlog_iteration_id = betterado_iteration.example.id

  # The default iteration is either a macro or one iteration, never both.
  default_iteration_macro = "@currentIteration"

  # Only the backlog levels named here are managed.
  backlog_visibilities = {
    "Microsoft.EpicCategory" = true
  }
}
