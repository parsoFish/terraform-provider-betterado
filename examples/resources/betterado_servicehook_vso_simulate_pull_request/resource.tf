# Simulate a pull request of an external Git repository. The github publisher
# needs a GitHub service connection in the organisation.
resource "betterado_servicehook_vso_simulate_pull_request" "example" {
  publisher_id = "github"
  event_type   = "externalgit.pullrequest"

  publisher_inputs = {
    repo               = "https://github.com/example/repo.git"
    connectedServiceId = "00000000-0000-0000-0000-000000000000"
  }

  business_justification = "Exercise the external pull request trigger"
}
