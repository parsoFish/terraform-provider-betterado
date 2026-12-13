data "betterado_project" "example" {
  name = "ExampleProject"
}

# Create a Trello card when a work item is created.
resource "betterado_servicehook_trello_create_card" "example" {
  publisher_id = "tfs"
  event_type   = "workitem.created"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  user_token = var.trello_user_token # kept from this configuration; the service never returns it
  board_id   = var.trello_board_id
  list_id    = var.trello_list_id
  labels     = "red,blue"
  add_to_top = true
}

variable "trello_user_token" {
  type        = string
  description = "Trello user token."
  sensitive   = true
}

variable "trello_board_id" {
  type        = string
  description = "Id of the Trello board."
}

variable "trello_list_id" {
  type        = string
  description = "Id of the Trello list."
}
