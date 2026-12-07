data "betterado_project" "example" {
  name = "Fabrikam"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Web"
}

resource "betterado_area" "web" {
  project_id = data.betterado_project.example.id
  name       = "Web"
}

resource "betterado_area" "api" {
  project_id = data.betterado_project.example.id
  name       = "Api"
}

# The team owns the Web area with everything below it, and the Api area alone.
resource "betterado_team_field_values" "example" {
  project_id    = data.betterado_project.example.id
  team_id       = betterado_team.example.id
  default_value = "${data.betterado_project.example.name}\\${betterado_area.web.name}"

  values = [
    {
      value            = "${data.betterado_project.example.name}\\${betterado_area.web.name}"
      include_children = true
    },
    {
      value = "${data.betterado_project.example.name}\\${betterado_area.api.name}"
    },
  ]
}
