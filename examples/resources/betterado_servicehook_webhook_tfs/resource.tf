data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_servicehook_webhook_tfs" "example" {
  project_id             = data.betterado_project.example.id
  url                    = "https://example.com/webhook"
  business_justification = "Notify the release tooling of pushes"

  http_headers = {
    "X-Source" = "azure-devops"
  }

  # Exactly one event block is required.
  git_push {}
}
