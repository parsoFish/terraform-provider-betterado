data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

# Card styling and tag colour rules of the team's taskboard. Within a kind the
# first matching rule wins.
#
# The service accepts these rules but cannot return them, so the resource is
# write-only: it does not detect changes made outside Terraform and cannot be
# imported, and destroying it leaves the rules on the service as they are.
resource "betterado_taskboard_card_rules" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id

  rules = [
    {
      kind   = "fill"
      name   = "Urgent"
      filter = "[System.Tags] contains 'urgent'"
      settings = {
        "background-color" = "#ffcccc"
        "title-color"      = "#990000"
      }
    },
    {
      # A tag colour rule is named after the tag and takes no filter.
      kind = "tagStyle"
      name = "blocked"
      settings = {
        "background-color" = "#ccffcc"
      }
    },
  ]
}
