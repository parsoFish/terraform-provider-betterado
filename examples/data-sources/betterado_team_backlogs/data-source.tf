data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

# Every backlog level of the team: Epics, Features, Stories and Tasks in the
# Agile process.
data "betterado_team_backlogs" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "backlog_levels" {
  value = [for level in data.betterado_team_backlogs.example.backlogs : level.name]
}
