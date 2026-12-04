data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyProject Team"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "Contributors"
}

# "add" mode (the default) manages only the members listed here and leaves
# members added by other means alone; "overwrite" removes every other member.
resource "betterado_team_members" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  mode       = "add"
  members = [
    data.betterado_group.contributors.descriptor,
  ]
}
