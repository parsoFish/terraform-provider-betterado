data "betterado_project" "owner" {
  name = "Example Project"
}

data "betterado_project" "consumer" {
  name = "Another Project"
}

resource "betterado_variable_group" "example" {
  project_id   = data.betterado_project.owner.id
  name         = "shared-config"
  description  = "Configuration shared by several projects"
  allow_access = true

  variable = [{
    name  = "REGION"
    value = "australiaeast"
  }]
}

# Makes the variable group usable from the other project. Destroying the share removes the group
# from that project only; the group stays in its own project.
resource "betterado_variable_group_project_share" "example" {
  variable_group_id = betterado_variable_group.example.id
  source_project_id = data.betterado_project.owner.id
  project_id        = data.betterado_project.consumer.id
}
