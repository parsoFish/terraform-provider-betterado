data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Fabrikam Platform"
}

# A delivery plan shows the work of its teams on a timeline. The service
# rejects a plan without at least one team.
resource "betterado_delivery_plan" "example" {
  project_id = data.betterado_project.example.id
  name       = "Fabrikam roadmap"

  team_backlog_mappings = [{
    team_id                 = betterado_team.example.id
    category_reference_name = "Microsoft.FeatureCategory"
  }]

  # How the plan's cards are rendered. core_fields is read-only: the service
  # derives it from the show_* settings.
  card_settings = {
    show_id                    = true
    show_parent                = true
    show_state                 = false
    show_tags                  = false
    show_empty_fields          = true
    show_child_rollup          = true
    show_assigned_to           = true
    assigned_to_display_format = "fullName"
  }
}
