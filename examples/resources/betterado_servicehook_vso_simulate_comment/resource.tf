# Simulate a comment on an external Git pull request.
resource "betterado_servicehook_vso_simulate_comment" "example" {
  publisher_id = "github"
  event_type   = "externalgit.issuecomment"

  publisher_inputs = {
    repo               = "https://github.com/example/repo.git"
    connectedServiceId = "00000000-0000-0000-0000-000000000000"
  }

  business_justification = "Exercise the external pull request comment trigger"
}
