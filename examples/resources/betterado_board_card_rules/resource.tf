data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

# Card styling and tag colour rules of the Stories board. Rules of one kind are
# listed together; within a kind the first matching rule wins.
resource "betterado_board_card_rules" "stories" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"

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
      kind       = "fill"
      name       = "Active bugs"
      is_enabled = false
      filter     = "[System.WorkItemType] = 'Bug' and [System.State] = 'Active'"
      settings = {
        "background-color" = "#ffffcc"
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
