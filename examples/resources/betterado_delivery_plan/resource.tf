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

  description = "Quarterly delivery roadmap"

  # The plan type; the service knows one, deliveryTimelineView (the default).
  type = "deliveryTimelineView"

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

  # The field criteria that select the work items the plan shows.
  criteria = [
    {
      field_name = "System.Tags"
      operator   = "Contains"
      value      = "roadmap"
    },
    {
      field_name       = "System.State"
      operator         = "="
      value            = "Active"
      logical_operator = "AND"
    },
  ]

  # Dated labels on the timeline.
  markers = [{
    color = "#ff0000"
    date  = "2031-01-31T00:00:00Z"
    label = "Launch"
  }]

  # Card style rules: the filter and its clauses are written together.
  style_settings = [{
    name       = "Roadmap cards"
    is_enabled = true
    filter     = "[System.Tags] Contains 'roadmap'"
    clauses = [{
      field_name = "System.Tags"
      operator   = "Contains"
      value      = "roadmap"
    }]
    settings = {
      "background-color" = "#ffcc00"
      "title-color"      = "#333333"
    }
  }]

  # Tag colours. A tag rule has a name, a switch and a background colour; the
  # service keeps no filter or clauses for it.
  tag_style_settings = [{
    name       = "urgent"
    is_enabled = true
    settings = {
      "background-color" = "#ff0000"
    }
  }]
}

# Read-only: user_permissions, revision, created_date, modified_date, created_by,
# modified_by.
