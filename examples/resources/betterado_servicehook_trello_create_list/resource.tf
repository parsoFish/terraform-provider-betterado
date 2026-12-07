variable "trello_user_token" {
  type      = string
  sensitive = true
}

data "betterado_project" "example" {
  name = "ExampleProject"
}

# Create a Trello list on a board for every push to the repository.
resource "betterado_servicehook_trello_create_list" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  user_token             = var.trello_user_token
  board_id               = "5f3a9c1b2d4e6f7a"
  add_to_bottom          = true
  list_name              = "Pushed: {{{message.text}}}"
  business_justification = "Track pushes on the team board"
}
