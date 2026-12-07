data "betterado_project" "example" {
  name = "ExampleProject"
}

variable "bamboo_password" {
  type      = string
  sensitive = true
}

# Queue the Bamboo plan PROJ-PLAN when someone pushes to main.
resource "betterado_servicehook_bamboo_queue_build" "on_push" {
  publisher_id = "tfs"
  event_type   = "git.push" # or build.complete, tfvc.checkin

  server_base_url        = "https://bamboo.example.com"
  username               = "builder"
  password               = var.bamboo_password
  plan_name              = "PROJ-PLAN"
  business_justification = "Queues the nightly plan on a push to main."

  publisher_inputs = {
    projectId = data.betterado_project.example.id
    branch    = "refs/heads/main"
  }
}

# A tfvc.checkin event needs the path to watch.
resource "betterado_servicehook_bamboo_queue_build" "on_checkin" {
  publisher_id = "tfs"
  event_type   = "tfvc.checkin"

  server_base_url = "https://bamboo.example.com"
  username        = "builder"
  password        = var.bamboo_password
  plan_name       = "PROJ-TFVC"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
    path      = "$/"
  }
}
