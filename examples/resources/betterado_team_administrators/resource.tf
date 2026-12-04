data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleTeam"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "Contributors"
}

# mode "add" (the default) keeps administrators that are not listed;
# mode "overwrite" removes every administrator that is not listed.
resource "betterado_team_administrators" "example" {
  project_id     = data.betterado_project.example.id
  team_id        = betterado_team.example.id
  mode           = "overwrite"
  administrators = [data.betterado_group.contributors.descriptor]
}
